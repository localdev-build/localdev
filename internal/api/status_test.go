package api

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	apimodels "github.com/localdev-build/localdev/internal/api/models"
	"github.com/localdev-build/localdev/internal/config"
	"github.com/localdev-build/localdev/internal/project"
)

type fakeCurator struct {
	services  map[string]project.BinaryStatus
	collector project.BinaryStatus
	outputs   map[string]project.ServiceOutput
	pastRuns  map[string][]project.BinaryStatus
	// environmentErr is what the environment and restart methods return.
	environmentErr error
	// spec, collectorSpec, startedAt and environment are what the matching methods return; a nil
	// spec is an empty project.
	spec          *config.ProjectSpec
	collectorSpec project.CollectorSpec
	startedAt     time.Time
	environment   project.EnvironmentState
}

func (f fakeCurator) ProjectSpec() *config.ProjectSpec {
	if f.spec == nil {
		return &config.ProjectSpec{}
	}
	return f.spec
}
func (f fakeCurator) CollectorSpec() project.CollectorSpec             { return f.collectorSpec }
func (f fakeCurator) StartedAt() time.Time                             { return f.startedAt }
func (f fakeCurator) ServiceStatuses() map[string]project.BinaryStatus { return f.services }
func (f fakeCurator) CollectorStatus() project.BinaryStatus            { return f.collector }
func (f fakeCurator) ServiceOutput(name string, stream project.OutputStream, maxLines int) (project.ServiceOutput, error) {
	output, ok := f.outputs[name]
	if !ok {
		return project.ServiceOutput{}, project.ErrUnknownService
	}
	output.Stream = stream
	if len(output.Lines) > maxLines {
		output.Lines, output.Truncated = output.Lines[len(output.Lines)-maxLines:], true
	}
	return output, nil
}

func (f fakeCurator) PastServiceRuns() map[string][]project.BinaryStatus { return f.pastRuns }
func (f fakeCurator) EnvironmentState() project.EnvironmentState         { return f.environment }
func (f fakeCurator) SetSharedEnvironment(map[string]string) error       { return f.environmentErr }
func (f fakeCurator) SetServiceEnvironment(string, map[string]string) error {
	return f.environmentErr
}
func (f fakeCurator) SaveEnvironment() error           { return f.environmentErr }
func (f fakeCurator) DiscardEnvironmentChanges() error { return f.environmentErr }
func (f fakeCurator) RestartService(string) (project.BinaryStatus, error) {
	return project.BinaryStatus{}, f.environmentErr
}
func (f fakeCurator) RestartAllServices() error { return f.environmentErr }

func TestGetProjectStatus(t *testing.T) {
	started := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	stopped := started.Add(time.Minute)
	curator := fakeCurator{
		services: map[string]project.BinaryStatus{
			"api":    {State: project.RunningState, PID: 4242, PGID: 4242, StartedAt: started},
			"worker": {State: project.CrashedState, StartedAt: started, StoppedAt: stopped, Err: errors.New("exit status 3")},
			"broken": {State: project.FailedState, Err: errors.New("no command configured")},
		},
		collector: project.BinaryStatus{State: project.RunningState, StartedAt: started},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := NewWebServer(ctx, "test", "localhost:2345", nil, embed.FS{}, curator)

	req := httptest.NewRequest(http.MethodGet, "http://localhost:2345/api/project/status", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body)
	}

	var got apimodels.ProjectStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := apimodels.ProjectStatusResponse{
		Services: map[string]apimodels.ProcessStatus{
			"api":    {Status: "running", PID: 4242, PGID: 4242, StartedAt: started},
			"worker": {Status: "crashed", StartedAt: started, StoppedAt: stopped, Error: "exit status 3"},
			"broken": {Status: "failed", Error: "no command configured"},
		},
		Collector: apimodels.ProcessStatus{Status: "running", StartedAt: started},
	}
	for name, w := range want.Services {
		if g := got.Services[name]; !g.StartedAt.Equal(w.StartedAt) || !g.StoppedAt.Equal(w.StoppedAt) || g.Status != w.Status || g.Error != w.Error || g.PID != w.PID || g.PGID != w.PGID {
			t.Errorf("services[%s] = %+v, want %+v", name, g, w)
		}
	}
	if len(got.Services) != len(want.Services) {
		t.Errorf("got %d services, want %d", len(got.Services), len(want.Services))
	}
	if got.Collector.Status != "running" {
		t.Errorf("collector = %+v", got.Collector)
	}

	// Zero times are omitted rather than sent as "0001-01-01T00:00:00Z".
	var raw struct {
		Services map[string]map[string]any `json:"services"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &raw)
	for _, field := range []string{"startedAt", "pid", "pgid"} {
		if _, ok := raw.Services["broken"][field]; ok {
			t.Errorf("a service that never ran has a %s: %v", field, raw.Services["broken"])
		}
	}
}
