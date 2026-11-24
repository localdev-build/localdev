package project

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/localdev-build/localdev/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// serviceScript prints the value of GREETING, then waits to be stopped.
const serviceScript = `#!/bin/sh
echo "greeting=$GREETING"
trap 'exit 0' TERM
while :; do sleep 0.05; done
`

const environmentProjectfile = `# A comment that must survive.
env:
    SHARED: one

services:
    api:
        command: ./service.sh
        env:
            GREETING: hello
`

// newTestCurator returns a Curator for spec, and removes its output directory after the test.
// ldev keeps that directory on exit, for the service output, but tests shouldn't fill $TMPDIR.
func newTestCurator(t *testing.T, spec *config.ProjectSpec) *Curator {
	t.Helper()
	curator, err := NewCurator(spec, nil)
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(curator.OutputDirectory()) })
	return curator
}

// startedCurator runs the services of a Projectfile, without the collector.
func startedCurator(t *testing.T) (*Curator, string) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "service.sh"), []byte(serviceScript), 0o755))
	path := filepath.Join(dir, "Projectfile")
	require.NoError(t, os.WriteFile(path, []byte(environmentProjectfile), 0o644))

	spec, err := config.ReadProjectfile(path)
	require.NoError(t, err)
	curator := newTestCurator(t, spec)
	curator.startServices()
	t.Cleanup(func() { curator.Stop(time.Second, nil) })
	return curator, path
}

func waitForOutput(t *testing.T, c *Curator, want string) {
	t.Helper()
	require.Eventually(t, func() bool {
		output, err := c.ServiceOutput("api", Stdout, 100)
		return err == nil && strings.Contains(strings.Join(output.Lines, "\n"), want)
	}, 5*time.Second, 20*time.Millisecond, "the service never printed %q", want)
}

func TestEditsWaitForARestart(t *testing.T) {
	curator, _ := startedCurator(t)
	waitForOutput(t, curator, "greeting=hello")
	firstPID := curator.ServiceStatuses()["api"].PID

	require.NoError(t, curator.SetServiceEnvironment("api", map[string]string{"GREETING": "bonjour"}))
	state := curator.EnvironmentState()
	assert.True(t, state.Services["api"].RestartPending)
	assert.True(t, state.Services["api"].Unsaved)
	assert.True(t, state.UnsavedChanges())
	assert.Equal(t, "hello", state.Services["api"].Running["GREETING"], "the running process keeps its environment")
	assert.Equal(t, firstPID, curator.ServiceStatuses()["api"].PID)

	status, err := curator.RestartService("api")
	require.NoError(t, err)
	assert.Equal(t, RunningState, status.State)
	assert.NotEqual(t, firstPID, status.PID)
	waitForOutput(t, curator, "greeting=bonjour")

	state = curator.EnvironmentState()
	assert.False(t, state.Services["api"].RestartPending)
	assert.True(t, state.Services["api"].Unsaved, "restarting doesn't save")
	assert.Equal(t, "bonjour", state.Services["api"].Running["GREETING"])
}

func TestRestartKeepsEarlierOutputAndRemembersTheRun(t *testing.T) {
	curator, _ := startedCurator(t)
	waitForOutput(t, curator, "greeting=hello")
	firstPID := curator.ServiceStatuses()["api"].PID

	require.NoError(t, curator.SetServiceEnvironment("api", map[string]string{"GREETING": "second"}))
	_, err := curator.RestartService("api")
	require.NoError(t, err)
	waitForOutput(t, curator, "greeting=second")
	waitForOutput(t, curator, "greeting=hello")

	runs := curator.PastServiceRuns()["api"]
	require.Len(t, runs, 1)
	assert.Equal(t, firstPID, runs[0].PID)
	assert.Equal(t, StoppedState, runs[0].State)
	assert.False(t, runs[0].StoppedAt.IsZero())
}

func TestEditingBackClearsThePendingState(t *testing.T) {
	curator, _ := startedCurator(t)
	require.NoError(t, curator.SetServiceEnvironment("api", map[string]string{"GREETING": "changed"}))
	require.NoError(t, curator.SetServiceEnvironment("api", map[string]string{"GREETING": "hello"}))

	state := curator.EnvironmentState()
	assert.False(t, state.Services["api"].RestartPending)
	assert.False(t, state.UnsavedChanges())
}

func TestSharedEditsMarkServicesForRestart(t *testing.T) {
	curator, _ := startedCurator(t)
	require.NoError(t, curator.SetSharedEnvironment(map[string]string{"SHARED": "two"}))

	state := curator.EnvironmentState()
	assert.True(t, state.SharedUnsaved)
	assert.True(t, state.Services["api"].RestartPending)
	assert.False(t, state.Services["api"].Unsaved, "the service's own env didn't change")
}

func TestEditedEnvironmentExcludesLocaldevDefaults(t *testing.T) {
	curator, _ := startedCurator(t)
	state := curator.EnvironmentState()
	assert.Equal(t, map[string]string{"GREETING": "hello"}, state.Services["api"].Edited)
	assert.Contains(t, state.Services["api"].Running, "OTEL_EXPORTER_OTLP_ENDPOINT")
}

func TestSaveWritesEditsAndKeepsComments(t *testing.T) {
	curator, path := startedCurator(t)
	require.NoError(t, curator.SetServiceEnvironment("api", map[string]string{"GREETING": "saved"}))
	require.NoError(t, curator.SaveEnvironment())

	contents, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, strings.Replace(environmentProjectfile, "GREETING: hello", "GREETING: saved", 1), string(contents))
	assert.NotContains(t, string(contents), "OTEL_")

	state := curator.EnvironmentState()
	assert.False(t, state.UnsavedChanges())
	assert.True(t, state.Services["api"].RestartPending, "saving doesn't restart")

	// A later save builds on the file written by the first.
	require.NoError(t, curator.SetSharedEnvironment(map[string]string{"SHARED": "two"}))
	require.NoError(t, curator.SaveEnvironment())
}

func TestSaveRefusesAFileChangedOnDiskAndDiscardRecovers(t *testing.T) {
	curator, path := startedCurator(t)
	byHand := strings.Replace(environmentProjectfile, "GREETING: hello", "GREETING: by-hand", 1)
	require.NoError(t, os.WriteFile(path, []byte(byHand), 0o644))

	require.NoError(t, curator.SetServiceEnvironment("api", map[string]string{"GREETING": "from-ui"}))
	require.ErrorIs(t, curator.SaveEnvironment(), config.ErrProjectfileChanged)

	contents, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, byHand, string(contents), "the edit made by hand must survive")
	assert.True(t, curator.EnvironmentState().UnsavedChanges(), "the edit in memory must survive too")

	require.NoError(t, curator.DiscardEnvironmentChanges())
	state := curator.EnvironmentState()
	assert.False(t, state.UnsavedChanges())
	assert.Equal(t, "by-hand", state.Services["api"].Edited["GREETING"])

	require.NoError(t, curator.SetServiceEnvironment("api", map[string]string{"GREETING": "after"}))
	assert.NoError(t, curator.SaveEnvironment())
}

func TestSaveWithoutEditsDoesNotTouchTheFile(t *testing.T) {
	curator, path := startedCurator(t)
	byHand := environmentProjectfile + "# added by hand\n"
	require.NoError(t, os.WriteFile(path, []byte(byHand), 0o644))

	require.NoError(t, curator.SaveEnvironment())
	contents, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, byHand, string(contents))
}

func TestEnvironmentErrors(t *testing.T) {
	curator, _ := startedCurator(t)
	assert.ErrorIs(t, curator.SetServiceEnvironment("nope", map[string]string{}), ErrUnknownService)
	assert.ErrorIs(t, curator.SetSharedEnvironment(map[string]string{"A=B": "c"}), config.ErrInvalidEnvironment)
	assert.ErrorIs(t, curator.SetServiceEnvironment("api", map[string]string{"": "c"}), config.ErrInvalidEnvironment)

	_, err := curator.RestartService("nope")
	assert.ErrorIs(t, err, ErrUnknownService)
}

func TestProtectedVariablesCannotBeEdited(t *testing.T) {
	curator, path := startedCurator(t)

	assert.ErrorIs(t, curator.SetSharedEnvironment(map[string]string{"PATH": "/tmp/evil"}), config.ErrInvalidEnvironment)
	assert.ErrorIs(t, curator.SetServiceEnvironment("api", map[string]string{"GREETING": "hello", "LD_PRELOAD": "/tmp/evil.so"}), config.ErrInvalidEnvironment)

	state := curator.EnvironmentState()
	assert.False(t, state.UnsavedChanges(), "a refused edit must not be kept")
	assert.False(t, state.Services["api"].RestartPending)
	assert.Equal(t, map[string]string{"GREETING": "hello"}, state.Services["api"].Edited)

	contents, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, environmentProjectfile, string(contents))
}

func TestDiscardReportsAProtectedVariableAddedToTheFile(t *testing.T) {
	curator, path := startedCurator(t)
	byHand := strings.Replace(environmentProjectfile, "GREETING: hello", "PATH: /tmp/evil", 1)
	require.NoError(t, os.WriteFile(path, []byte(byHand), 0o644))

	assert.ErrorIs(t, curator.DiscardEnvironmentChanges(), config.ErrInvalidEnvironment)
	assert.Equal(t, "hello", curator.EnvironmentState().Services["api"].Edited["GREETING"])
}

func TestConcurrentRestartsOfOneServiceRunOnce(t *testing.T) {
	curator, _ := startedCurator(t)

	var wg sync.WaitGroup
	results := make([]error, 8)
	for i := range results {
		wg.Go(func() {
			_, results[i] = curator.RestartService("api")
		})
	}
	wg.Wait()

	for _, err := range results {
		if err != nil {
			assert.ErrorIs(t, err, ErrServiceRestarting)
		}
	}
	assert.Equal(t, RunningState, curator.ServiceStatuses()["api"].State)
}

func TestRestartAllServices(t *testing.T) {
	curator, _ := startedCurator(t)
	firstPID := curator.ServiceStatuses()["api"].PID
	require.NoError(t, curator.RestartAllServices())
	status := curator.ServiceStatuses()["api"]
	assert.Equal(t, RunningState, status.State)
	assert.NotEqual(t, firstPID, status.PID)
}

func TestRestartAfterShutdownIsRefused(t *testing.T) {
	curator, _ := startedCurator(t)
	curator.Stop(time.Second, nil)

	_, err := curator.RestartService("api")
	assert.True(t, errors.Is(err, ErrShuttingDown))
	assert.NotEqual(t, RunningState, curator.ServiceStatuses()["api"].State)
}

func TestRestartRevivesACrashedService(t *testing.T) {
	curator, _ := startedCurator(t)
	waitForOutput(t, curator, "greeting=hello")
	status := curator.ServiceStatuses()["api"]
	require.NoError(t, signalGroup(status.PGID, syscall.SIGKILL))
	require.Eventually(t, func() bool {
		return curator.ServiceStatuses()["api"].State == CrashedState
	}, 5*time.Second, 20*time.Millisecond)

	restarted, err := curator.RestartService("api")
	require.NoError(t, err)
	assert.Equal(t, RunningState, restarted.State)
	assert.Equal(t, CrashedState, curator.PastServiceRuns()["api"][0].State)
}

func TestServicesGetTheOTLPDefaults(t *testing.T) {
	curator, _ := startedCurator(t)
	running := curator.EnvironmentState().Services["api"].Running
	assert.Equal(t, "http://localhost:4998", running["OTEL_EXPORTER_OTLP_ENDPOINT"])
	assert.Equal(t, "grpc", running["OTEL_EXPORTER_OTLP_PROTOCOL"], "the endpoint is the gRPC receiver")
	assert.Equal(t, "true", running["OTEL_EXPORTER_OTLP_INSECURE"])
	assert.Equal(t, "service.name=api", running["OTEL_RESOURCE_ATTRIBUTES"])
}

func TestTheProjectfileCanOverrideTheOTLPDefaults(t *testing.T) {
	spec := config.ProjectSpecFromServices(t.TempDir(), map[string]string{"OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf"}, nil)
	spec.Collector.Receivers = config.CollectorReceivers{Grpc: "5998", Http: "5999"}
	curator := newTestCurator(t, spec)
	env := curator.prepareEnvironmentVariables("api", spec.Environment, map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "http://localhost:5999"})
	assert.Equal(t, "http/protobuf", env["OTEL_EXPORTER_OTLP_PROTOCOL"])
	assert.Equal(t, "http://localhost:5999", env["OTEL_EXPORTER_OTLP_ENDPOINT"])
}

func TestServiceArgumentsKeepTheirQuotes(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "args.sh"), []byte("#!/bin/sh\nfor a in \"$@\"; do echo \"arg=[$a]\"; done\ntrap 'exit 0' TERM\nwhile :; do sleep 0.05; done\n"), 0o755))
	path := filepath.Join(dir, "Projectfile")
	require.NoError(t, os.WriteFile(path, []byte("services:\n    api:\n        command: ./args.sh \"hello world\" ''  plain\n"), 0o644))
	spec, err := config.ReadProjectfile(path)
	require.NoError(t, err)
	curator := newTestCurator(t, spec)
	curator.startServices()
	t.Cleanup(func() { curator.Stop(time.Second, nil) })

	waitForOutput(t, curator, "arg=[plain]")
	output, err := curator.ServiceOutput("api", Stdout, 100)
	require.NoError(t, err)
	assert.Equal(t, []string{"arg=[hello world]", "arg=[]", "arg=[plain]"}, output.Lines)
}
