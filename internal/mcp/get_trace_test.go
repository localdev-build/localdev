package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/localdev-build/localdev/internal/search"
	"github.com/localdev-build/localdev/internal/store"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// orderStartedAt returns a time n tenths of a millisecond after the failed order started.
func orderStartedAt(tenthsOfAMillisecond int) time.Time {
	return todayAt(15, 10, 1, 280).Add(time.Duration(tenthsOfAMillisecond) * 100 * time.Microsecond)
}

// spansOfTheFailedOrder is the request worker crashed in, sorted by start time as the search engine
// returns them: gateway checks the cache three times, then calls worker, which queries the
// database and panics; gateway answers 502.
func spansOfTheFailedOrder() []store.Span {
	return []store.Span{
		{TraceID: crashTraceID, SpanID: "a1", Name: "POST /orders", Kind: store.ServerSpanKind, Service: "gateway",
			Start: orderStartedAt(0), End: orderStartedAt(7380),
			Status: store.ErrorSpanStatus, StatusMessage: "upstream worker failed: 502",
			Attributes: map[string]any{"http.request.method": "POST", "http.route": "/orders", "http.response.status_code": int64(502)}},
		{TraceID: crashTraceID, SpanID: "b1", ParentSpanID: "a1", Name: "GET", Kind: store.ClientSpanKind, Service: "gateway",
			Start: orderStartedAt(10), End: orderStartedAt(12)},
		{TraceID: crashTraceID, SpanID: "b2", ParentSpanID: "a1", Name: "GET", Kind: store.ClientSpanKind, Service: "gateway",
			Start: orderStartedAt(13), End: orderStartedAt(17)},
		{TraceID: crashTraceID, SpanID: "b3", ParentSpanID: "a1", Name: "GET", Kind: store.ClientSpanKind, Service: "gateway",
			Start: orderStartedAt(18), End: orderStartedAt(20)},
		{TraceID: crashTraceID, SpanID: "d1", ParentSpanID: "a1", Name: "reconcile order", Kind: store.InternalSpanKind, Service: "worker",
			Start: orderStartedAt(50), End: orderStartedAt(7000),
			Status: store.ErrorSpanStatus, StatusMessage: "assignment to entry in nil map",
			Attributes: map[string]any{"order.id": "o-1042"},
			Events: []store.SpanEvent{{Time: orderStartedAt(6990), Name: "exception", Attributes: map[string]any{
				"exception.type":       "runtime.Error",
				"exception.message":    "assignment to entry in nil map",
				"exception.stacktrace": "goroutine 1 [running]:\nmain.reconcile()\n\t/src/worker/main.go:88 +0x1d",
			}}}},
		{TraceID: crashTraceID, SpanID: "e1", ParentSpanID: "d1", Name: "SELECT orders", Kind: store.ClientSpanKind, Service: "worker",
			Start: orderStartedAt(60), End: orderStartedAt(180),
			Attributes: map[string]any{"db.statement": "SELECT * FROM orders WHERE id = $1"},
			Events:     []store.SpanEvent{{Time: orderStartedAt(70), Name: "connection acquired", Attributes: map[string]any{"pool.size": int64(4)}}}},
	}
}

func TestGetTrace(t *testing.T) {
	tests := []struct {
		name  string
		spans []store.Span
		input getTraceInput
		want  string
	}{
		{
			name:  "a tree; repeated calls folded; details of failed spans only",
			spans: spansOfTheFailedOrder(),
			input: getTraceInput{TraceID: crashTraceID},
			want: "now: 15:13:14 UTC\n" +
				"trace 4bf92f3577b34da6a3ce929d0e0e4736: started 15:10:01.280, took 738ms, 6 spans (2 failed), services: gateway, worker\n" +
				"start  took   span\n" +
				"+0s    738ms  gateway POST /orders (server)  ERROR: upstream worker failed: 502\n" +
				"                attributes: http.request.method=\"POST\", http.response.status_code=502, http.route=\"/orders\"\n" +
				"+1ms   1ms      gateway GET (client) ×3, each 200µs to 400µs\n" +
				"+5ms   695ms    worker reconcile order  ERROR: assignment to entry in nil map\n" +
				"                  attributes: order.id=\"o-1042\"\n" +
				"                  exception at +699ms: runtime.Error: assignment to entry in nil map\n" +
				"                    goroutine 1 [running]:\n" +
				"                    main.reconcile()\n" +
				"                    \t/src/worker/main.go:88 +0x1d\n" +
				"+6ms   12ms       worker SELECT orders (client)\n",
		},
		{
			name:  "attributes: every span, with its attributes and events, none folded",
			spans: spansOfTheFailedOrder(),
			input: getTraceInput{TraceID: crashTraceID, Attributes: true},
			want: "now: 15:13:14 UTC\n" +
				"trace 4bf92f3577b34da6a3ce929d0e0e4736: started 15:10:01.280, took 738ms, 6 spans (2 failed), services: gateway, worker\n" +
				"start   took   span\n" +
				"+0s     738ms  gateway POST /orders (server)  ERROR: upstream worker failed: 502\n" +
				"                 attributes: http.request.method=\"POST\", http.response.status_code=502, http.route=\"/orders\"\n" +
				"+1ms    200µs    gateway GET (client)\n" +
				"+1.3ms  400µs    gateway GET (client)\n" +
				"+1.8ms  200µs    gateway GET (client)\n" +
				"+5ms    695ms    worker reconcile order  ERROR: assignment to entry in nil map\n" +
				"                   attributes: order.id=\"o-1042\"\n" +
				"                   exception at +699ms: runtime.Error: assignment to entry in nil map\n" +
				"                     goroutine 1 [running]:\n" +
				"                     main.reconcile()\n" +
				"                     \t/src/worker/main.go:88 +0x1d\n" +
				"+6ms    12ms       worker SELECT orders (client)\n" +
				"                     attributes: db.statement=\"SELECT * FROM orders WHERE id = $1\"\n" +
				"                     event connection acquired at +7ms: pool.size=4\n",
		},
		{
			// projectWithEveryState: worker crashed at 15:10:02, so gateway's root span is the one
			// that hasn't arrived here.
			name:  "the root span missing: cut short by the crash, orphans at the top level",
			spans: spansOfTheFailedOrder()[4:],
			input: getTraceInput{TraceID: crashTraceID},
			want: "now: 15:13:14 UTC\n" +
				"trace 4bf92f3577b34da6a3ce929d0e0e4736: started 15:10:01.285, took 695ms, 2 spans (1 failed), services: worker\n" +
				"cut short: worker crashed at 15:10:02 (exit status 2)\n" +
				"root span missing: the first span of the request hasn't arrived, because it's still running or" +
				" its service stopped before sending it. Spans whose parent hasn't arrived are at the top level.\n" +
				"start  took   span\n" +
				"+0s    695ms  worker reconcile order (parent span missing)  ERROR: assignment to entry in nil map\n" +
				"                attributes: order.id=\"o-1042\"\n" +
				"                exception at +694ms: runtime.Error: assignment to entry in nil map\n" +
				"                  goroutine 1 [running]:\n" +
				"                  main.reconcile()\n" +
				"                  \t/src/worker/main.go:88 +0x1d\n" +
				"+1ms   12ms     worker SELECT orders (client)\n",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			useUTCAsLocal(t)
			searcher := &fakeTelemetrySearcher{spans: map[string][]store.Span{crashTraceID: test.spans}}
			server := newSearchTestServer(projectWithEveryState(), searcher)

			result, _, err := server.getTrace(context.Background(), nil, test.input)
			require.NoError(t, err)
			assert.Equal(t, test.want, resultText(t, result))
		})
	}
}

// queryLoop is a request that queries the database once per product, the N+1 pattern: twelve
// SELECTs in a row, two cache reads, then three more SELECTs, the middle one failed.
func queryLoop() []store.Span {
	spans := []store.Span{{TraceID: crashTraceID, SpanID: "root", Name: "GET /products", Kind: store.ServerSpanKind,
		Service: "gateway", Start: orderStartedAt(0), End: orderStartedAt(1000)}}
	add := func(name string, status store.SpanStatus, tenths int) {
		start := orderStartedAt(10 + 20*len(spans))
		spans = append(spans, store.Span{TraceID: crashTraceID, SpanID: fmt.Sprintf("s%d", len(spans)), ParentSpanID: "root",
			Name: name, Kind: store.ClientSpanKind, Service: "gateway", Status: status,
			Start: start, End: start.Add(time.Duration(tenths) * 100 * time.Microsecond)})
	}
	for i := range 12 {
		add("SELECT product", store.UnsetSpanStatus, 10+10*(i%2)) // 1ms and 2ms
	}
	add("redis GET", store.UnsetSpanStatus, 2)
	add("redis GET", store.UnsetSpanStatus, 2)
	add("SELECT product", store.UnsetSpanStatus, 10)
	add("SELECT product", store.ErrorSpanStatus, 10)
	add("SELECT product", store.UnsetSpanStatus, 10)
	return spans
}

func TestGetTraceFoldsRunsOfTheSameOperation(t *testing.T) {
	useUTCAsLocal(t)
	server := newSearchTestServer(projectWithEveryState(), &fakeTelemetrySearcher{spans: map[string][]store.Span{crashTraceID: queryLoop()}})

	result, _, err := server.getTrace(context.Background(), nil, getTraceInput{TraceID: crashTraceID})
	require.NoError(t, err)
	text := resultText(t, result)

	// Twelve in a row are one line, with how long the run took and each took.
	assert.Contains(t, text, "+3ms   24ms     gateway SELECT product (client) ×12, each 1ms to 2ms\n")
	// Two are too few to fold; a failed span is never folded, and splits the run around it.
	assert.Equal(t, 2, strings.Count(text, "gateway redis GET (client)\n"), text)
	assert.Equal(t, 2, strings.Count(text, "gateway SELECT product (client)\n"), text)
	assert.Equal(t, 1, strings.Count(text, "gateway SELECT product (client)  ERROR\n"), text)

	// With attributes, every span has its own line.
	result, _, err = server.getTrace(context.Background(), nil, getTraceInput{TraceID: crashTraceID, Attributes: true})
	require.NoError(t, err)
	assert.Equal(t, 15, strings.Count(resultText(t, result), "SELECT product"))
}

// TestGetTraceCutsLargeTraces checks a trace with 400 different operations: the tree stops after
// 300 lines, but a failed span after the cut is still shown, and the rest are counted.
func TestGetTraceCutsLargeTraces(t *testing.T) {
	useUTCAsLocal(t)
	spans := []store.Span{{TraceID: crashTraceID, SpanID: "root", Name: "batch", Service: "worker",
		Start: orderStartedAt(0), End: orderStartedAt(10000)}}
	for i := range 400 {
		span := store.Span{TraceID: crashTraceID, SpanID: fmt.Sprintf("s%d", i), ParentSpanID: "root", Name: fmt.Sprintf("step %03d", i),
			Service: "worker", Start: orderStartedAt(i + 1), End: orderStartedAt(i + 2)}
		if i == 399 {
			span.Status, span.StatusMessage = store.ErrorSpanStatus, "disk full"
		}
		spans = append(spans, span)
	}
	server := newSearchTestServer(projectWithEveryState(), &fakeTelemetrySearcher{spans: map[string][]store.Span{crashTraceID: spans}})

	result, _, err := server.getTrace(context.Background(), nil, getTraceInput{TraceID: crashTraceID})
	require.NoError(t, err)
	text := resultText(t, result)

	assert.Contains(t, text, "worker step 298\n")
	assert.NotContains(t, text, "worker step 299\n")
	assert.Contains(t, text, "failed spans not shown above:\n")
	assert.Contains(t, text, "worker step 399  ERROR: disk full\n")
	assert.True(t, strings.HasSuffix(text, "\n100 more spans not shown: the tree is cut after 300 lines.\n"), text)
}

func TestGetTraceCutsLongStackTraces(t *testing.T) {
	useUTCAsLocal(t)
	spans := spansOfTheFailedOrder()
	spans[4].Events[0].Attributes["exception.stacktrace"] = strings.TrimSuffix(strings.Repeat("main.recurse()\n", 40), "\n")
	server := newSearchTestServer(projectWithEveryState(), &fakeTelemetrySearcher{spans: map[string][]store.Span{crashTraceID: spans}})

	result, _, err := server.getTrace(context.Background(), nil, getTraceInput{TraceID: crashTraceID})
	require.NoError(t, err)
	text := resultText(t, result)

	assert.Equal(t, 30, strings.Count(text, "main.recurse()"))
	assert.Contains(t, text, "  … 10 more lines of the stack trace not shown\n")
}

func TestGetTraceAcceptsUppercaseIDs(t *testing.T) {
	useUTCAsLocal(t)
	server := newSearchTestServer(projectWithEveryState(), &fakeTelemetrySearcher{spans: map[string][]store.Span{crashTraceID: spansOfTheFailedOrder()}})

	result, _, err := server.getTrace(context.Background(), nil, getTraceInput{TraceID: strings.ToUpper(crashTraceID)})
	require.NoError(t, err)
	assert.Contains(t, resultText(t, result), "trace 4bf92f3577b34da6a3ce929d0e0e4736: started")
}

func TestGetTraceErrors(t *testing.T) {
	tests := []struct {
		name      string
		traceID   string
		traceErr  error
		wantError string
	}{
		{
			name:      "too short",
			traceID:   "4bf92f35",
			wantError: `invalid trace_id "4bf92f35": a trace ID is 32 hexadecimal characters, as search_traces and search_logs show it`,
		},
		{
			name:      "not hexadecimal",
			traceID:   "zzf92f3577b34da6a3ce929d0e0e4736",
			wantError: `invalid trace_id "zzf92f3577b34da6a3ce929d0e0e4736": a trace ID is 32 hexadecimal characters, as search_traces and search_logs show it`,
		},
		{
			name:      "empty",
			wantError: `invalid trace_id "": a trace ID is 32 hexadecimal characters, as search_traces and search_logs show it`,
		},
		{
			name:    "not received, or dropped",
			traceID: "0af7651916cd43dd8448eb211c80319c",
			wantError: "trace 0af7651916cd43dd8448eb211c80319c not found: it hasn't arrived yet (spans arrive up to ~10 s after a request)," +
				" or it was dropped to make room for newer ones",
		},
		{
			name:      "the search fails",
			traceID:   crashTraceID,
			traceErr:  errors.New("store closed"),
			wantError: "could not get trace 4bf92f3577b34da6a3ce929d0e0e4736: store closed",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			searcher := &fakeTelemetrySearcher{spans: map[string][]store.Span{crashTraceID: spansOfTheFailedOrder()}, traceErr: test.traceErr}
			server := newSearchTestServer(projectWithEveryState(), searcher)

			result, _, err := server.getTrace(context.Background(), nil, getTraceInput{TraceID: test.traceID})
			assert.Nil(t, result)
			assert.EqualError(t, err, test.wantError)
			if test.traceErr != nil {
				assert.True(t, errors.Is(err, test.traceErr), "got %v", err)
			}
		})
	}
}

// TestGetTraceExits checks that the search gets every service process that ended, as for
// search_traces, so get_trace and search_traces agree on which traces were cut short.
func TestGetTraceExits(t *testing.T) {
	searcher := &fakeTelemetrySearcher{spans: map[string][]store.Span{crashTraceID: spansOfTheFailedOrder()}}
	server := newSearchTestServer(projectWithARestartedGateway(), searcher)

	_, _, err := server.getTrace(context.Background(), nil, getTraceInput{TraceID: crashTraceID})
	require.NoError(t, err)
	assert.ElementsMatch(t, []search.ProcessExit{
		{Service: "worker", At: todayAt(15, 10, 2, 0), Crashed: true, Reason: "exit status 2"},
		{Service: "oneshot", At: todayAt(14, 1, 2, 0), Crashed: false, Reason: "exited"},
		{Service: "gateway", At: todayAt(15, 10, 3, 0), Crashed: true, Reason: "signal: killed"},
	}, searcher.lastTraceExits)
}

func TestGetTraceOverMCP(t *testing.T) {
	useUTCAsLocal(t)
	ctx := context.Background()
	server := newSearchTestServer(projectWithEveryState(), &fakeTelemetrySearcher{spans: map[string][]store.Span{crashTraceID: spansOfTheFailedOrder()}})
	session := connectTestClient(t, server)

	t.Run("a trace", func(t *testing.T) {
		result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{
			Name:      "get_trace",
			Arguments: map[string]any{"trace_id": crashTraceID, "attributes": true},
		})
		require.NoError(t, err)
		assert.False(t, result.IsError)

		direct, _, err := server.getTrace(ctx, nil, getTraceInput{TraceID: crashTraceID, Attributes: true})
		require.NoError(t, err)
		assert.Equal(t, resultText(t, direct), resultText(t, result))
	})

	t.Run("a trace that isn't there is a tool error the model can act on", func(t *testing.T) {
		result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{
			Name:      "get_trace",
			Arguments: map[string]any{"trace_id": "0af7651916cd43dd8448eb211c80319c"},
		})
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, resultText(t, result), "not found: it hasn't arrived yet")
	})

	invalidArguments := []struct {
		name      string
		arguments map[string]any
	}{
		{"no trace_id", map[string]any{}},
		{"attributes isn't a boolean", map[string]any{"trace_id": crashTraceID, "attributes": "yes"}},
		{"span_id isn't an argument", map[string]any{"trace_id": crashTraceID, "span_id": "d1"}},
	}
	for _, test := range invalidArguments {
		t.Run(test.name, func(t *testing.T) {
			result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: "get_trace", Arguments: test.arguments})
			require.NoError(t, err)
			assert.True(t, result.IsError, "the call should fail: %s", resultText(t, result))
		})
	}
}
