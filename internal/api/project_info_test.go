package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/localdev-build/localdev/internal/config"
	"github.com/localdev-build/localdev/internal/project"
)

func getJSON(t *testing.T, server *WebServer, path string) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, localRequest(http.MethodGet, path, ""))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return body
}

func TestGetProjectInfo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Projectfile")
	require.NoError(t, os.WriteFile(path, []byte(`
env:
    SHARED: "1"
services:
    api:
        command: ./api --port 8080
        env:
            PORT: "8080"
    worker:
        command: ./worker
`), 0o600))
	spec, err := config.ReadProjectfile(path)
	require.NoError(t, err)

	started := time.Date(2026, 11, 24, 9, 30, 0, 0, time.UTC)
	server := environmentServer(t, fakeCurator{
		spec:      spec,
		startedAt: started,
		environment: project.EnvironmentState{
			ProjectfilePath: path,
			Shared:          map[string]string{"SHARED": "1"},
			Services: map[string]project.ServiceEnvironment{
				"api": {
					Edited:         map[string]string{"PORT": "9090"},
					Running:        map[string]string{"PORT": "8080", "SHARED": "1"},
					Unsaved:        true,
					RestartPending: true,
				},
			},
		},
	})

	assert.Equal(t, map[string]any{
		"startAt":            "2026-11-24T09:30:00Z",
		"projectfile":        path,
		"environment":        map[string]any{"SHARED": "1"},
		"environmentUnsaved": false,
		"unsavedChanges":     true,
		"binaries": map[string]any{
			"api": map[string]any{
				"command":            "./api --port 8080",
				"environment":        map[string]any{"PORT": "9090"},
				"runningEnvironment": map[string]any{"PORT": "8080", "SHARED": "1"},
				"environmentUnsaved": true,
				"restartPending":     true,
			},
			"worker": map[string]any{
				"command":            "./worker",
				"environmentUnsaved": false,
				"restartPending":     false,
			},
		},
	}, getJSON(t, server, "/api/project/info"))
}

func TestGetCollectorInfo(t *testing.T) {
	server := environmentServer(t, fakeCurator{collectorSpec: project.CollectorSpec{
		BinaryPath:      "/opt/ldev/localdevcollector",
		Arguments:       []string{"--config", "/tmp/localdev1/collector.yaml"},
		Env:             map[string]string{"GRPC_RECEIVER_PORT": "4998", "HTTP_RECEIVER_PORT": "4999"},
		CollectorConfig: "/tmp/localdev1/collector.yaml",
		Status:          project.RunningState,
	}})

	assert.Equal(t, map[string]any{
		"location":  "/opt/ldev/localdevcollector",
		"arguments": []any{"--config", "/tmp/localdev1/collector.yaml"},
		"log_file":  "/tmp/localdev1/collector.yaml",
		"env":       map[string]any{"GRPC_RECEIVER_PORT": "4998", "HTTP_RECEIVER_PORT": "4999"},
		"status":    project.RunningState.String(),
	}, getJSON(t, server, "/api/project/collector"))
}
