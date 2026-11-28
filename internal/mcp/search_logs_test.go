package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/localdev-build/localdev/internal/models"
	"github.com/localdev-build/localdev/internal/search"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// crashTraceID is the request in which worker crashed (projectWithEveryState: it stopped at 15:10:02).
const crashTraceID = "4bf92f3577b34da6a3ce929d0e0e4736"

// todayAt returns a time on statusNow's day.
func todayAt(hour, minute, second, millisecond int) time.Time {
	return time.Date(2026, 11, 27, hour, minute, second, millisecond*int(time.Millisecond), time.UTC)
}

// logsAroundTheCrash are the logs before and during worker's crash, newest first, as the search
// engine returns them: a request that worker retried and then panicked in, and the gateway error
// it caused. The messages are as services send them: coloured, with \r\n, with a stack trace.
func logsAroundTheCrash() []models.Logline {
	return []models.Logline{
		{Timestamp: todayAt(15, 10, 2, 19), Level: models.Error, Service: "gateway",
			Message: "upstream worker failed: 502", TraceID: crashTraceID},
		{Timestamp: todayAt(15, 10, 2, 17), Level: models.Error, Service: "worker",
			Message: "panic: assignment to entry in nil map\n\ngoroutine 1 [running]:\nmain.reconcile()\n\t/src/worker/main.go:88\n",
			TraceID: crashTraceID},
		{Timestamp: todayAt(15, 10, 1, 284), Level: models.Warn, Service: "worker",
			Message: "\x1b[33mretrying\x1b[0m reconcile (attempt 3)", TraceID: crashTraceID},
		{Timestamp: todayAt(15, 9, 58, 500), Level: models.Info, Service: "gateway", Message: "GET /orders 200\r\n"},
	}
}

func TestSearchLogs(t *testing.T) {
	tests := []struct {
		name  string
		logs  []models.Logline
		input searchLogsInput
		want  string
	}{
		{
			name: "oldest first, aligned, multi-line messages indented, cleaned of terminal escapes",
			logs: logsAroundTheCrash(),
			want: "now: 15:13:14 UTC\n" +
				"4 matching logs, oldest first:\n" +
				"15:09:58.500  info   gateway  GET /orders 200\n" +
				"15:10:01.284  warn   worker   retrying reconcile (attempt 3)  trace_id=4bf92f3577b34da6a3ce929d0e0e4736\n" +
				"15:10:02.017  error  worker   panic: assignment to entry in nil map  trace_id=4bf92f3577b34da6a3ce929d0e0e4736\n" +
				"\n" +
				"    goroutine 1 [running]:\n" +
				"    main.reconcile()\n" +
				"    \t/src/worker/main.go:88\n" +
				"15:10:02.019  error  gateway  upstream worker failed: 502  trace_id=4bf92f3577b34da6a3ce929d0e0e4736\n",
		},
		{
			name:  "more logs than the limit: the newest, and how many there are",
			logs:  logsAroundTheCrash(),
			input: searchLogsInput{Limit: 2},
			want: "now: 15:13:14 UTC\n" +
				"the newest 2 of 4 matching logs, oldest first (narrow with level, services, query or since):\n" +
				"15:10:02.017  error  worker   panic: assignment to entry in nil map  trace_id=4bf92f3577b34da6a3ce929d0e0e4736\n" +
				"\n" +
				"    goroutine 1 [running]:\n" +
				"    main.reconcile()\n" +
				"    \t/src/worker/main.go:88\n" +
				"15:10:02.019  error  gateway  upstream worker failed: 502  trace_id=4bf92f3577b34da6a3ce929d0e0e4736\n",
		},
		{
			name: "one log",
			logs: logsAroundTheCrash()[:1],
			want: "now: 15:13:14 UTC\n" +
				"1 matching log, oldest first:\n" +
				"15:10:02.019  error  gateway  upstream worker failed: 502  trace_id=4bf92f3577b34da6a3ce929d0e0e4736\n",
		},
		{
			name: "logs from another day show their date",
			logs: []models.Logline{
				{Timestamp: todayAt(15, 10, 2, 19), Level: models.Error, Service: "gateway", Message: "upstream worker failed: 502"},
				{Timestamp: time.Date(2026, 11, 26, 23, 59, 59, 250*int(time.Millisecond), time.UTC), Level: models.Debug,
					Service: "worker", Message: "cache warmed"},
			},
			want: "now: 15:13:14 UTC\n" +
				"2 matching logs, oldest first:\n" +
				"2026-11-26 23:59:59.250  debug  worker   cache warmed\n" +
				"15:10:02.019             error  gateway  upstream worker failed: 502\n",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			useUTCAsLocal(t)
			server := newSearchTestServer(projectWithEveryState(), &fakeTelemetrySearcher{logs: test.logs})

			result, _, err := server.searchLogs(context.Background(), nil, test.input)
			require.NoError(t, err)
			assert.Equal(t, test.want, resultText(t, result))
		})
	}
}

// TestSearchLogsOptions checks how the arguments become a search: level is the lowest level to
// include, since is a time before now, and limit is 50 unless asked and never more than 200.
func TestSearchLogsOptions(t *testing.T) {
	tests := []struct {
		name  string
		input searchLogsInput
		want  search.SearchLogsOptions
	}{
		{
			name: "no arguments: every log, the newest 50",
			want: search.SearchLogsOptions{Limit: 50},
		},
		{
			name:  "a level and every level above it",
			input: searchLogsInput{Level: "warn"},
			want:  search.SearchLogsOptions{Levels: []models.LogLevel{models.Warn, models.Error, models.Fatal}, Limit: 50},
		},
		{
			name:  "levels are case-insensitive",
			input: searchLogsInput{Level: "ERROR"},
			want:  search.SearchLogsOptions{Levels: []models.LogLevel{models.Error, models.Fatal}, Limit: 50},
		},
		{
			name:  "fatal is only fatal",
			input: searchLogsInput{Level: "fatal"},
			want:  search.SearchLogsOptions{Levels: []models.LogLevel{models.Fatal}, Limit: 50},
		},
		{
			name:  "trace is every level",
			input: searchLogsInput{Level: "trace"},
			want: search.SearchLogsOptions{Levels: []models.LogLevel{
				models.Trace, models.Debug, models.Info, models.Warn, models.Error, models.Fatal}, Limit: 50},
		},
		{
			name:  "since a duration ago",
			input: searchLogsInput{Since: "15m"},
			want:  search.SearchLogsOptions{From: statusNow.Add(-15 * time.Minute), Limit: 50},
		},
		{
			name:  "since a time",
			input: searchLogsInput{Since: "2026-11-27T14:00:00Z"},
			want:  search.SearchLogsOptions{From: todayAt(14, 0, 0, 0), Limit: 50},
		},
		{
			name:  "a limit",
			input: searchLogsInput{Limit: 7},
			want:  search.SearchLogsOptions{Limit: 7},
		},
		{
			name:  "the maximum limit",
			input: searchLogsInput{Limit: 200},
			want:  search.SearchLogsOptions{Limit: 200},
		},
		{
			name:  "a limit over the maximum is capped",
			input: searchLogsInput{Limit: 1000},
			want:  search.SearchLogsOptions{Limit: 200},
		},
		{
			name:  "query, services and trace_id go to the search as they are",
			input: searchLogsInput{Query: "Timeout", Services: []string{"gateway", "worker"}, TraceID: crashTraceID},
			want: search.SearchLogsOptions{Query: "Timeout", Services: []string{"gateway", "worker"},
				TraceID: crashTraceID, Limit: 50},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			searcher := &fakeTelemetrySearcher{logs: logsAroundTheCrash()}
			server := newSearchTestServer(projectWithEveryState(), searcher)

			_, _, err := server.searchLogs(context.Background(), nil, test.input)
			require.NoError(t, err)
			require.NotNil(t, searcher.lastLogOptions, "the tool didn't search")
			assert.Equal(t, test.want, *searcher.lastLogOptions)
		})
	}
}

func TestSearchLogsErrors(t *testing.T) {
	tests := []struct {
		name      string
		input     searchLogsInput
		searchErr error
		wantError string
	}{
		{
			name:      "an unknown level",
			input:     searchLogsInput{Level: "critical"},
			wantError: `unknown level "critical": use trace, debug, info, warn, error or fatal`,
		},
		{
			name:      "since isn't a time: the error says which forms work",
			input:     searchLogsInput{Since: "yesterday"},
			wantError: `invalid since: "yesterday" is not a time: use a duration ago ("10m", "2h", "1d"), an RFC 3339 time or Unix milliseconds`,
		},
		{
			name:      "a negative limit",
			input:     searchLogsInput{Limit: -1},
			wantError: "invalid limit -1: use a number of logs between 1 and 200",
		},
		{
			name:      "the search fails",
			searchErr: errors.New("store closed"),
			wantError: "could not search the logs: store closed",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			searcher := &fakeTelemetrySearcher{logs: logsAroundTheCrash(), err: test.searchErr}
			server := newSearchTestServer(projectWithEveryState(), searcher)

			result, _, err := server.searchLogs(context.Background(), nil, test.input)
			assert.Nil(t, result)
			assert.EqualError(t, err, test.wantError)
			if test.searchErr == nil {
				assert.Nil(t, searcher.lastLogOptions, "invalid arguments shouldn't get as far as a search")
			}
		})
	}
}

func TestSearchLogsKeepsTheSearchErrorForErrorsIs(t *testing.T) {
	storeClosed := errors.New("store closed")
	server := newSearchTestServer(projectWithEveryState(), &fakeTelemetrySearcher{err: storeClosed})

	_, _, err := server.searchLogs(context.Background(), nil, searchLogsInput{})
	assert.True(t, errors.Is(err, storeClosed), "got %v", err)
}

// TestSearchLogsWithoutMatches checks that finding nothing is an answer, not an error, and that it
// says what was searched and what to try next.
func TestSearchLogsWithoutMatches(t *testing.T) {
	const (
		openTelemetryNote = "A service has logs here only if it sends them over OpenTelemetry, under its service.name" +
			" (ldev sets it to the Projectfile name, but a service can change it). service_output shows what a" +
			" service printed to stdout and stderr instead.\n"
		lateLogsNote = "Logs arrive up to ~10 s after they're written: if you expect some, search again shortly.\n"
	)
	tests := []struct {
		name  string
		input searchLogsInput
		want  string
	}{
		{
			name: "no filters: no logs at all",
			want: "ldev has received no logs yet.\n" + openTelemetryNote + lateLogsNote,
		},
		{
			name:  "services: where logs come from, and service_output",
			input: searchLogsInput{Level: "error", Services: []string{"wroker"}, Since: "15m"},
			want: "No logs match: levels error, fatal; services wroker; since 15m (14:58:14). Fewer filters or a longer since find more.\n" +
				openTelemetryNote + lateLogsNote,
		},
		{
			name:  "query and trace_id",
			input: searchLogsInput{Query: "timeout", TraceID: crashTraceID},
			want: "No logs match: query \"timeout\"; trace_id 4bf92f3577b34da6a3ce929d0e0e4736. Fewer filters or a longer since find more.\n" +
				lateLogsNote,
		},
		{
			name:  "since another day shows the date",
			input: searchLogsInput{Since: "2026-11-26T09:00:00Z"},
			want: "No logs match: since 2026-11-26T09:00:00Z (2026-11-26 09:00:00). Fewer filters or a longer since find more.\n" +
				lateLogsNote,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			useUTCAsLocal(t)
			server := newSearchTestServer(projectWithEveryState(), &fakeTelemetrySearcher{})

			result, _, err := server.searchLogs(context.Background(), nil, test.input)
			require.NoError(t, err)
			assert.False(t, result.IsError)
			assert.Equal(t, test.want, resultText(t, result))
		})
	}
}

// TestSearchLogsOverMCP calls the tool the way an agent does: the arguments arrive as JSON and go
// through the SDK's schema validation first.
func TestSearchLogsOverMCP(t *testing.T) {
	useUTCAsLocal(t)
	ctx := context.Background()

	t.Run("logs", func(t *testing.T) {
		searcher := &fakeTelemetrySearcher{logs: logsAroundTheCrash()}
		server := newSearchTestServer(projectWithEveryState(), searcher)
		session := connectTestClient(t, server)

		result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{
			Name:      "search_logs",
			Arguments: map[string]any{"level": "error", "services": []string{"worker"}, "since": "5m", "limit": 1},
		})
		require.NoError(t, err)
		assert.False(t, result.IsError)
		assert.Equal(t, search.SearchLogsOptions{
			Levels:   []models.LogLevel{models.Error, models.Fatal},
			Services: []string{"worker"},
			From:     statusNow.Add(-5 * time.Minute),
			Limit:    1,
		}, *searcher.lastLogOptions)
		assert.Equal(t, "now: 15:13:14 UTC\n"+
			"the newest 1 of 4 matching logs, oldest first (narrow with level, services, query or since):\n"+
			"15:10:02.019  error  gateway  upstream worker failed: 502  trace_id=4bf92f3577b34da6a3ce929d0e0e4736\n",
			resultText(t, result))
	})

	server := newSearchTestServer(projectWithEveryState(), &fakeTelemetrySearcher{})
	session := connectTestClient(t, server)

	t.Run("no logs is an answer, not an error", func(t *testing.T) {
		result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: "search_logs"})
		require.NoError(t, err)
		assert.False(t, result.IsError)
		assert.True(t, strings.HasPrefix(resultText(t, result), "ldev has received no logs yet.\n"), resultText(t, result))
	})

	t.Run("an unknown level is a tool error the model can act on", func(t *testing.T) {
		result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{
			Name:      "search_logs",
			Arguments: map[string]any{"level": "critical"},
		})
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Equal(t, `unknown level "critical": use trace, debug, info, warn, error or fatal`, resultText(t, result))
	})

	invalidArguments := []struct {
		name      string
		arguments map[string]any
	}{
		{"services isn't a list", map[string]any{"services": "worker"}},
		{"limit isn't a number", map[string]any{"limit": "ten"}},
		{"level isn't a string", map[string]any{"level": 5}},
		{"service, as service_output calls it, isn't an argument here", map[string]any{"service": "worker"}},
	}
	for _, test := range invalidArguments {
		t.Run(test.name, func(t *testing.T) {
			result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: "search_logs", Arguments: test.arguments})
			require.NoError(t, err)
			assert.True(t, result.IsError, "the call should fail: %s", resultText(t, result))
		})
	}
}

func TestShortenMessage(t *testing.T) {
	tests := []struct {
		name    string
		message string
		want    string
	}{
		{"empty", "", ""},
		{"short", "listening on :8080", "listening on :8080"},
		{"exactly the maximum", strings.Repeat("x", 1000), strings.Repeat("x", 1000)},
		{"one over the maximum", strings.Repeat("x", 1001), strings.Repeat("x", 1000) + "… (cut, 1001 characters in all)"},
		// Characters, not bytes: é is two bytes, and isn't cut in half.
		{"counts characters", strings.Repeat("é", 1500), strings.Repeat("é", 1000) + "… (cut, 1500 characters in all)"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := shortenMessage(test.message)
			assert.Equal(t, test.want, got)
			assert.True(t, utf8.ValidString(got), "the message isn't valid UTF-8 any more")
		})
	}
}

func TestCleanLogMessage(t *testing.T) {
	tests := []struct {
		name    string
		message string
		want    string
	}{
		{"plain text stays", "listening on :8080", "listening on :8080"},
		{"a trailing newline is dropped", "done\n", "done"},
		{"Windows line endings", "first\r\nsecond\r\n", "first\nsecond"},
		{"empty lines inside stay", "first\n\nsecond", "first\n\nsecond"},
		{"colours on every line", "\x1b[31mERROR\x1b[0m failed\n\x1b[2mat main.go:12\x1b[0m", "ERROR failed\nat main.go:12"},
		{"a progress bar: what was shown last", "10%\r50%\r100%", "100%"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, cleanLogMessage(test.message))
		})
	}
}

func TestLogTime(t *testing.T) {
	useUTCAsLocal(t)
	tests := []struct {
		name string
		at   time.Time
		want string
	}{
		{"earlier today, with milliseconds", todayAt(15, 10, 2, 17), "15:10:02.017"},
		{"a whole second", todayAt(15, 10, 2, 0), "15:10:02.000"},
		{"yesterday", time.Date(2026, 11, 26, 23, 59, 59, 250*int(time.Millisecond), time.UTC), "2026-11-26 23:59:59.250"},
		{"another time zone", time.Date(2026, 11, 28, 0, 30, 0, 500*int(time.Millisecond), time.FixedZone("UTC+1", 3600)), "23:30:00.500"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, logTime(test.at, statusNow))
		})
	}
}
