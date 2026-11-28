package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/localdev-build/localdev/internal/project"
	"github.com/localdev-build/localdev/internal/search"
	"github.com/localdev-build/localdev/internal/store"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rootSpanMissingNote follows a table with a trace whose root span hasn't arrived.
const rootSpanMissingNote = "root span missing: the first span of the request hasn't arrived, because it's still running or" +
	" its service stopped before sending it; root shows the earliest span that did arrive.\n"

// tracesAroundTheCrash are the traces of projectWithEveryState, newest first, as the search engine
// returns them, one of each status:
//   - a slow query still running in gateway: incomplete;
//   - a request with two failed spans: error;
//   - the request worker crashed in (at 15:10:02), whose root span never arrived: interrupted;
//   - a request that went fine: ok;
//   - oneshot's migration, whose root span was lost when it exited (at 14:01:02): interrupted.
//
// The durations cover each way traceDuration rounds.
func tracesAroundTheCrash() []store.TraceSummary {
	return []store.TraceSummary{
		{TraceID: "6e0cd3a1b7f24c5d9e8f0a1b2c3d4e5f", Root: store.Span{Service: "gateway", Name: "SELECT orders"}, RootMissing: true,
			Start: todayAt(15, 13, 10, 0), End: todayAt(15, 13, 10, 0).Add(740 * time.Microsecond),
			SpanCount: 2, Services: []string{"gateway"}},
		{TraceID: "5b8efff798038103d269b633813fc60c", Root: store.Span{Service: "gateway", Name: "GET /cart"},
			Start: todayAt(15, 10, 5, 4), End: todayAt(15, 10, 5, 4).Add(1234600 * time.Microsecond),
			SpanCount: 9, ErrorCount: 2, Services: []string{"gateway"}},
		{TraceID: crashTraceID, Root: store.Span{Service: "worker", Name: "reconcile order"}, RootMissing: true,
			Start: todayAt(15, 10, 1, 280), End: todayAt(15, 10, 1, 912),
			SpanCount: 4, Services: []string{"gateway", "worker"}},
		{TraceID: "0af7651916cd43dd8448eb211c80319c", Root: store.Span{Service: "gateway", Name: "GET /orders"},
			Start: todayAt(15, 9, 58, 500), End: todayAt(15, 9, 58, 500).Add(12340 * time.Microsecond),
			SpanCount: 4, Services: []string{"gateway", "worker"}},
		{TraceID: "a3ce929d0e0e47364bf92f3577b34da6", Root: store.Span{Service: "oneshot", Name: "migrate"}, RootMissing: true,
			Start: todayAt(14, 0, 43, 100), End: todayAt(14, 0, 43, 100).Add(1440 * time.Microsecond),
			SpanCount: 1, Services: []string{"oneshot"}},
	}
}

// projectWithARestartedGateway is projectWithEveryState after gateway was killed at 15:10:03 and
// restarted: its earlier run is a past run.
func projectWithARestartedGateway() fakeProjectReporter {
	reporter := projectWithEveryState()
	reporter.pastRuns = map[string][]project.BinaryStatus{
		"gateway": {{State: project.CrashedState, PID: 4398, PGID: 4398, StartedAt: todayAt(14, 0, 42, 0),
			StoppedAt: todayAt(15, 10, 3, 0), Err: errors.New("signal: killed")}},
	}
	return reporter
}

func TestSearchTraces(t *testing.T) {
	tests := []struct {
		name     string
		reporter fakeProjectReporter
		traces   []store.TraceSummary
		input    searchTracesInput
		want     string
	}{
		{
			name:     "oldest first, with each status and why a trace was cut short",
			reporter: projectWithEveryState(),
			traces:   tracesAroundTheCrash(),
			want: "now: 15:13:14 UTC\n" +
				"5 matching traces, oldest first:\n" +
				"started       took   status       spans        root                                        services         trace_id\n" +
				"14:00:43.100  1.4ms  interrupted  1            oneshot migrate (root span missing)         oneshot          a3ce929d0e0e47364bf92f3577b34da6  cut short: oneshot stopped at 14:01:02 (exited)\n" +
				"15:09:58.500  12ms   ok           4            gateway GET /orders                         gateway, worker  0af7651916cd43dd8448eb211c80319c\n" +
				"15:10:01.280  632ms  interrupted  4            worker reconcile order (root span missing)  gateway, worker  4bf92f3577b34da6a3ce929d0e0e4736  cut short: worker crashed at 15:10:02 (exit status 2)\n" +
				"15:10:05.004  1.23s  error        9, 2 failed  gateway GET /cart                           gateway          5b8efff798038103d269b633813fc60c\n" +
				"15:13:10.000  740µs  incomplete   2            gateway SELECT orders (root span missing)   gateway          6e0cd3a1b7f24c5d9e8f0a1b2c3d4e5f\n" +
				rootSpanMissingNote,
		},
		{
			name:     "more traces than the limit: the newest, and how many there are",
			reporter: projectWithEveryState(),
			traces:   tracesAroundTheCrash(),
			input:    searchTracesInput{Limit: 2},
			want: "now: 15:13:14 UTC\n" +
				"the newest 2 of 5 matching traces, oldest first (narrow with status, services, min_duration, query or since):\n" +
				"started       took   status      spans        root                                       services  trace_id\n" +
				"15:10:05.004  1.23s  error       9, 2 failed  gateway GET /cart                          gateway   5b8efff798038103d269b633813fc60c\n" +
				"15:13:10.000  740µs  incomplete  2            gateway SELECT orders (root span missing)  gateway   6e0cd3a1b7f24c5d9e8f0a1b2c3d4e5f\n" +
				rootSpanMissingNote,
		},
		{
			name:     "one trace, with its root span: no note",
			reporter: projectWithEveryState(),
			traces:   tracesAroundTheCrash()[3:4],
			want: "now: 15:13:14 UTC\n" +
				"1 matching trace, oldest first:\n" +
				"started       took  status  spans  root                 services         trace_id\n" +
				"15:09:58.500  12ms  ok      4      gateway GET /orders  gateway, worker  0af7651916cd43dd8448eb211c80319c\n",
		},
		{
			// The gateway run that was killed is in PastServiceRuns, not in ServiceStatuses.
			name:     "a restarted service's earlier run counts too, and exits are in the order they happened",
			reporter: projectWithARestartedGateway(),
			traces:   tracesAroundTheCrash()[2:3],
			want: "now: 15:13:14 UTC\n" +
				"1 matching trace, oldest first:\n" +
				"started       took   status       spans  root                                        services         trace_id\n" +
				"15:10:01.280  632ms  interrupted  4      worker reconcile order (root span missing)  gateway, worker  4bf92f3577b34da6a3ce929d0e0e4736  cut short: worker crashed at 15:10:02 (exit status 2); gateway crashed at 15:10:03 (signal: killed)\n" +
				rootSpanMissingNote,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			useUTCAsLocal(t)
			server := newSearchTestServer(test.reporter, &fakeTelemetrySearcher{traces: test.traces})

			result, _, err := server.searchTraces(context.Background(), nil, test.input)
			require.NoError(t, err)
			assert.Equal(t, test.want, resultText(t, result))
		})
	}
}

// TestSearchTracesOptions checks how the arguments become a search: status is a filter,
// min_duration a Go duration, since a time before now, and limit is 20 unless asked and never
// more than 100. TestSearchTracesExits checks Exits.
func TestSearchTracesOptions(t *testing.T) {
	tests := []struct {
		name  string
		input searchTracesInput
		want  search.ListTracesOptions
	}{
		{
			name: "no arguments: every trace, the newest 20",
			want: search.ListTracesOptions{Limit: 20},
		},
		{
			name:  "failed traces",
			input: searchTracesInput{Status: "error"},
			want:  search.ListTracesOptions{Status: search.ErrorTraces, Limit: 20},
		},
		{
			name:  "complete traces without errors",
			input: searchTracesInput{Status: "ok"},
			want:  search.ListTracesOptions{Status: search.OKTraces, Limit: 20},
		},
		{
			name:  "a minimum duration",
			input: searchTracesInput{MinDuration: "500ms"},
			want:  search.ListTracesOptions{MinDuration: 500 * time.Millisecond, Limit: 20},
		},
		{
			name:  "a minimum duration in minutes and seconds",
			input: searchTracesInput{MinDuration: "1m30s"},
			want:  search.ListTracesOptions{MinDuration: 90 * time.Second, Limit: 20},
		},
		{
			name:  "since a duration ago",
			input: searchTracesInput{Since: "15m"},
			want:  search.ListTracesOptions{From: statusNow.Add(-15 * time.Minute), Limit: 20},
		},
		{
			name:  "a limit",
			input: searchTracesInput{Limit: 7},
			want:  search.ListTracesOptions{Limit: 7},
		},
		{
			name:  "the maximum limit",
			input: searchTracesInput{Limit: 100},
			want:  search.ListTracesOptions{Limit: 100},
		},
		{
			name:  "a limit over the maximum is capped",
			input: searchTracesInput{Limit: 1000},
			want:  search.ListTracesOptions{Limit: 100},
		},
		{
			name:  "services and query go to the search as they are",
			input: searchTracesInput{Services: []string{"gateway", "worker"}, Query: "POST /orders"},
			want:  search.ListTracesOptions{Services: []string{"gateway", "worker"}, Query: "POST /orders", Limit: 20},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			searcher := &fakeTelemetrySearcher{traces: tracesAroundTheCrash()}
			server := newSearchTestServer(projectWithEveryState(), searcher)

			_, _, err := server.searchTraces(context.Background(), nil, test.input)
			require.NoError(t, err)
			require.NotNil(t, searcher.lastTraceOptions, "the tool didn't search")
			got := *searcher.lastTraceOptions
			got.Exits = nil
			assert.Equal(t, test.want, got)
		})
	}
}

// TestSearchTracesExits checks that the search gets every service process that ended: crashed and
// stopped services, and the earlier runs of restarted ones; not running services, and not the
// failed one, which never ran.
func TestSearchTracesExits(t *testing.T) {
	searcher := &fakeTelemetrySearcher{}
	server := newSearchTestServer(projectWithARestartedGateway(), searcher)

	_, _, err := server.searchTraces(context.Background(), nil, searchTracesInput{})
	require.NoError(t, err)
	require.NotNil(t, searcher.lastTraceOptions, "the tool didn't search")
	assert.ElementsMatch(t, []search.ProcessExit{
		{Service: "worker", At: todayAt(15, 10, 2, 0), Crashed: true, Reason: "exit status 2"},
		{Service: "oneshot", At: todayAt(14, 1, 2, 0), Crashed: false, Reason: "exited"},
		{Service: "gateway", At: todayAt(15, 10, 3, 0), Crashed: true, Reason: "signal: killed"},
	}, searcher.lastTraceOptions.Exits)
}

func TestSearchTracesErrors(t *testing.T) {
	tests := []struct {
		name      string
		input     searchTracesInput
		wantError string
	}{
		{
			name:      "an unknown status",
			input:     searchTracesInput{Status: "failed"},
			wantError: `invalid status "failed": use "error" or "ok"`,
		},
		{
			name:      "min_duration in words",
			input:     searchTracesInput{MinDuration: "2 seconds"},
			wantError: `invalid min_duration "2 seconds": use a duration like 500ms or 2s`,
		},
		{
			name:      "min_duration without a unit",
			input:     searchTracesInput{MinDuration: "500"},
			wantError: `invalid min_duration "500": use a duration like 500ms or 2s`,
		},
		{
			name:      "a negative min_duration",
			input:     searchTracesInput{MinDuration: "-1s"},
			wantError: `invalid min_duration "-1s": use a duration like 500ms or 2s`,
		},
		{
			name:      "since isn't a time: the error says which forms work",
			input:     searchTracesInput{Since: "yesterday"},
			wantError: `invalid since: "yesterday" is not a time: use a duration ago ("10m", "2h", "1d"), an RFC 3339 time or Unix milliseconds`,
		},
		{
			name:      "a negative limit",
			input:     searchTracesInput{Limit: -1},
			wantError: "invalid limit -1: use a number of traces between 1 and 100",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			searcher := &fakeTelemetrySearcher{traces: tracesAroundTheCrash()}
			server := newSearchTestServer(projectWithEveryState(), searcher)

			result, _, err := server.searchTraces(context.Background(), nil, test.input)
			assert.Nil(t, result)
			assert.EqualError(t, err, test.wantError)
			assert.Nil(t, searcher.lastTraceOptions, "invalid arguments shouldn't get as far as a search")
		})
	}
}

// TestSearchTracesWithoutMatches checks that finding nothing is an answer, not an error, and that
// it says what was searched and what to try next.
func TestSearchTracesWithoutMatches(t *testing.T) {
	const (
		openTelemetryNote = "A service has traces here only if it sends spans over OpenTelemetry, under its service.name" +
			" (ldev sets it to the Projectfile name, but a service can change it).\n"
		lateSpansNote = "Spans arrive up to ~10 s after a request: if you expect a trace, search again shortly.\n"
	)
	tests := []struct {
		name  string
		input searchTracesInput
		want  string
	}{
		{
			name: "no filters: no traces at all",
			want: "ldev has received no traces yet.\n" + openTelemetryNote + lateSpansNote,
		},
		{
			name:  "every filter, and where traces come from",
			input: searchTracesInput{Status: "error", Services: []string{"wroker"}, MinDuration: "2s", Query: "POST /orders", Since: "15m"},
			want: "No traces match: status error; services wroker; min_duration 2s; query \"POST /orders\"; since 15m (14:58:14)." +
				" Fewer filters or a longer since find more.\n" + openTelemetryNote + lateSpansNote,
		},
		{
			name:  "without services, no note on where traces come from",
			input: searchTracesInput{Status: "ok"},
			want:  "No traces match: status ok. Fewer filters or a longer since find more.\n" + lateSpansNote,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			useUTCAsLocal(t)
			server := newSearchTestServer(projectWithEveryState(), &fakeTelemetrySearcher{})

			result, _, err := server.searchTraces(context.Background(), nil, test.input)
			require.NoError(t, err)
			assert.False(t, result.IsError)
			assert.Equal(t, test.want, resultText(t, result))
		})
	}
}

// TestSearchTracesOverMCP calls the tool the way an agent does: the arguments arrive as JSON and go
// through the SDK's schema validation first.
func TestSearchTracesOverMCP(t *testing.T) {
	useUTCAsLocal(t)
	ctx := context.Background()

	t.Run("traces", func(t *testing.T) {
		searcher := &fakeTelemetrySearcher{traces: tracesAroundTheCrash()}
		server := newSearchTestServer(projectWithEveryState(), searcher)
		session := connectTestClient(t, server)

		result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{
			Name: "search_traces",
			Arguments: map[string]any{"status": "error", "services": []string{"worker"}, "min_duration": "100ms",
				"since": "5m", "limit": 1},
		})
		require.NoError(t, err)
		assert.False(t, result.IsError)
		got := *searcher.lastTraceOptions
		got.Exits = nil
		assert.Equal(t, search.ListTracesOptions{
			Status:      search.ErrorTraces,
			Services:    []string{"worker"},
			MinDuration: 100 * time.Millisecond,
			From:        statusNow.Add(-5 * time.Minute),
			Limit:       1,
		}, got)
		assert.Equal(t, "now: 15:13:14 UTC\n"+
			"the newest 1 of 5 matching traces, oldest first (narrow with status, services, min_duration, query or since):\n"+
			"started       took   status      spans  root                                       services  trace_id\n"+
			"15:13:10.000  740µs  incomplete  2      gateway SELECT orders (root span missing)  gateway   6e0cd3a1b7f24c5d9e8f0a1b2c3d4e5f\n"+
			rootSpanMissingNote, resultText(t, result))
	})

	server := newSearchTestServer(projectWithEveryState(), &fakeTelemetrySearcher{})
	session := connectTestClient(t, server)

	t.Run("no traces is an answer, not an error", func(t *testing.T) {
		result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: "search_traces"})
		require.NoError(t, err)
		assert.False(t, result.IsError)
		assert.True(t, strings.HasPrefix(resultText(t, result), "ldev has received no traces yet.\n"), resultText(t, result))
	})

	t.Run("an unknown status is a tool error the model can act on", func(t *testing.T) {
		result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{
			Name:      "search_traces",
			Arguments: map[string]any{"status": "failed"},
		})
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Equal(t, `invalid status "failed": use "error" or "ok"`, resultText(t, result))
	})

	invalidArguments := []struct {
		name      string
		arguments map[string]any
	}{
		{"services isn't a list", map[string]any{"services": "worker"}},
		{"limit isn't a number", map[string]any{"limit": "ten"}},
		{"min_duration as a number of milliseconds", map[string]any{"min_duration": 500}},
		{"trace_id, as search_logs calls it, isn't an argument here", map[string]any{"trace_id": crashTraceID}},
	}
	for _, test := range invalidArguments {
		t.Run(test.name, func(t *testing.T) {
			result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: "search_traces", Arguments: test.arguments})
			require.NoError(t, err)
			assert.True(t, result.IsError, "the call should fail: %s", resultText(t, result))
		})
	}
}

func TestTraceDuration(t *testing.T) {
	tests := []struct {
		duration time.Duration
		want     string
	}{
		{0, "0s"},
		{740400 * time.Nanosecond, "740µs"},
		{1440 * time.Microsecond, "1.4ms"},
		{12340 * time.Microsecond, "12ms"},
		{632400 * time.Microsecond, "632ms"},
		{1234600 * time.Microsecond, "1.23s"},
		{90*time.Second + 500*time.Millisecond, "1m30.5s"},
	}
	for _, test := range tests {
		t.Run(test.want, func(t *testing.T) {
			assert.Equal(t, test.want, traceDuration(test.duration))
		})
	}
}
