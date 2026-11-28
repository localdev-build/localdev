package mcp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/localdev-build/localdev/internal/project"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// projectWithEveryState has one service in each state, as ldev reports them: a failed service never
// ran, so it has no PID and no times; a crashed one keeps its PID and has an exit error.
func projectWithEveryState() fakeProjectReporter {
	started := statusNow.Add(-(time.Hour + 12*time.Minute + 32*time.Second)) // 14:00:42
	return fakeProjectReporter{
		services: map[string]project.BinaryStatus{
			"gateway": {State: project.RunningState, PID: 4420, PGID: 4420, StartedAt: started},
			"worker": {State: project.CrashedState, PID: 4433, PGID: 4433, StartedAt: started,
				StoppedAt: statusNow.Add(-(3*time.Minute + 12*time.Second)), Err: errors.New("exit status 2")},
			"broken": {State: project.FailedState, Err: errors.New(`exec: "./brokn": no such file or directory`)},
			"oneshot": {State: project.StoppedState, PID: 4450, PGID: 4450, StartedAt: started,
				StoppedAt: started.Add(20 * time.Second)},
		},
		collector: project.BinaryStatus{State: project.RunningState, PID: 4411, PGID: 4411, StartedAt: started},
		startedAt: started.Add(-time.Second), // 14:00:41
	}
}

func TestProjectStatus(t *testing.T) {
	useUTCAsLocal(t)
	server := newTestServer(projectWithEveryState())

	result, _, err := server.projectStatus(context.Background(), nil, struct{}{})
	require.NoError(t, err)

	// The services are sorted by name, after the collector. Empty cells stay empty: no PID 0 and
	// no zero times for the service that never ran.
	want := `now: 15:13:14 UTC
started at: 14:00:41 (1h12m33s ago)
4 services: 1 running, 1 failed, 1 crashed, 1 stopped
name       status   PID   started at               stopped at               Error
collector  running  4411  14:00:42 (1h12m32s ago)
broken     failed                                                           exec: "./brokn": no such file or directory
gateway    running  4420  14:00:42 (1h12m32s ago)
oneshot    stopped  4450  14:00:42 (1h12m32s ago)  14:01:02 (1h12m12s ago)
worker     crashed  4433  14:00:42 (1h12m32s ago)  15:10:02 (3m12s ago)     exit status 2
`
	assert.Equal(t, want, resultText(t, result))
}

// TestProjectStatusWithOneService checks the count line uses the singular: "1 service", not "1 services".
func TestProjectStatusWithOneService(t *testing.T) {
	useUTCAsLocal(t)
	started := statusNow.Add(-10 * time.Minute)
	server := newTestServer(fakeProjectReporter{
		services:  map[string]project.BinaryStatus{"demo": {State: project.RunningState, PID: 4420, PGID: 4420, StartedAt: started}},
		collector: project.BinaryStatus{State: project.RunningState, PID: 4411, PGID: 4411, StartedAt: started},
		startedAt: started,
	})

	result, _, err := server.projectStatus(context.Background(), nil, struct{}{})
	require.NoError(t, err)
	assert.Contains(t, resultText(t, result), "\n1 service: 1 running, 0 failed, 0 crashed, 0 stopped\n")
}

func TestProjectStatusWithoutServicesAndACrashedCollector(t *testing.T) {
	useUTCAsLocal(t)
	started := statusNow.Add(-10 * time.Minute)
	server := newTestServer(fakeProjectReporter{
		services: map[string]project.BinaryStatus{},
		collector: project.BinaryStatus{State: project.CrashedState, PID: 4411, PGID: 4411, StartedAt: started,
			StoppedAt: started.Add(5 * time.Second), Err: errors.New("exit status 1")},
		startedAt: started,
	})

	result, _, err := server.projectStatus(context.Background(), nil, struct{}{})
	require.NoError(t, err)

	want := `now: 15:13:14 UTC
started at: 15:03:14 (10m0s ago)
0 services: 0 running, 0 failed, 0 crashed, 0 stopped
name       status   PID   started at            stopped at            Error
collector  crashed  4411  15:03:14 (10m0s ago)  15:03:19 (9m55s ago)  exit status 1
`
	assert.Equal(t, want, resultText(t, result))
}

// TestProjectStatusOverMCP calls the tool the way an agent does, through an MCP client session.
func TestProjectStatusOverMCP(t *testing.T) {
	useUTCAsLocal(t)
	ctx := context.Background()
	server := newTestServer(projectWithEveryState())
	session := connectTestClient(t, server)

	tools, err := session.ListTools(ctx, nil)
	require.NoError(t, err)
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		// Agents choose tools by their description; no tool in v1 changes anything (MCP.md).
		assert.NotEmpty(t, tool.Description, "%s has no description", tool.Name)
		if assert.NotNil(t, tool.Annotations, "%s has no annotations", tool.Name) {
			assert.True(t, tool.Annotations.ReadOnlyHint, "%s isn't marked read-only", tool.Name)
		}
	}
	assert.Contains(t, names, "project_status")

	result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: "project_status"})
	require.NoError(t, err)
	assert.False(t, result.IsError)

	direct, _, err := server.projectStatus(ctx, nil, struct{}{})
	require.NoError(t, err)
	assert.Equal(t, resultText(t, direct), resultText(t, result))
}

func TestClockTime(t *testing.T) {
	useUTCAsLocal(t)
	tests := []struct {
		name string
		at   time.Time
		want string
	}{
		{"earlier today", time.Date(2026, 11, 27, 14, 0, 42, 0, time.UTC), "14:00:42"},
		{"just after midnight", time.Date(2026, 11, 27, 0, 0, 1, 0, time.UTC), "00:00:01"},
		{"yesterday", time.Date(2026, 11, 26, 23, 59, 59, 0, time.UTC), "2026-11-26 23:59:59"},
		{"a year ago, same day", time.Date(2025, 11, 27, 15, 0, 0, 0, time.UTC), "2025-11-27 15:00:00"},
		// Times in another zone are shown in local time, and compared by the local day.
		{"another time zone", time.Date(2026, 11, 28, 0, 30, 0, 0, time.FixedZone("UTC+1", 3600)), "23:30:00"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, clockTime(test.at, statusNow))
		})
	}
}

func TestElapsedTime(t *testing.T) {
	tests := []struct {
		name  string
		since time.Duration
		want  string
	}{
		{"under a second", 400 * time.Millisecond, "0s"},
		{"rounds to the nearest second", 41*time.Second + 600*time.Millisecond, "42s"},
		{"minutes", 3*time.Minute + 12*time.Second, "3m12s"},
		{"hours", time.Hour + 12*time.Minute + 33*time.Second, "1h12m33s"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, elapsedTime(statusNow.Add(-test.since), statusNow))
		})
	}
}
