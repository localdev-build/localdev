package search

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/localdev-build/localdev/internal/store"

	commonv1pb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcev1pb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracesv1pb "go.opentelemetry.io/proto/otlp/trace/v1"
)

func traceID(n byte) []byte { b := make([]byte, 16); b[0], b[15] = 0xab, n; return b }
func spanID(n byte) []byte  { b := make([]byte, 8); b[7] = n; return b }

// rootSpans returns an export from service with one root span per trace: n, name, start
// (seconds after t0), duration and error.
func rootSpans(service string, spans ...struct {
	n        byte
	name     string
	start    int
	duration time.Duration
	err      bool
}) []*tracesv1pb.ResourceSpans {
	var protoSpans []*tracesv1pb.Span
	for _, s := range spans {
		p := &tracesv1pb.Span{
			TraceId:           traceID(s.n),
			SpanId:            spanID(s.n),
			Name:              s.name,
			StartTimeUnixNano: uint64(at(s.start).UnixNano()),
			EndTimeUnixNano:   uint64(at(s.start).Add(s.duration).UnixNano()),
		}
		if s.err {
			p.Status = &tracesv1pb.Status{Code: tracesv1pb.Status_STATUS_CODE_ERROR}
		}
		protoSpans = append(protoSpans, p)
	}
	return []*tracesv1pb.ResourceSpans{{
		Resource: &resourcev1pb.Resource{Attributes: []*commonv1pb.KeyValue{{
			Key: "service.name", Value: &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: service}},
		}}},
		ScopeSpans: []*tracesv1pb.ScopeSpans{{Spans: protoSpans}},
	}}
}

type spanSpec = struct {
	n        byte
	name     string
	start    int
	duration time.Duration
	err      bool
}

func newTraceEngine(t *testing.T) *Engine {
	t.Helper()
	s, err := store.New(10, 10, 100)
	require.NoError(t, err)
	s.AppendTraces(rootSpans("checkout",
		spanSpec{1, "GET /cart", 0, 20 * time.Millisecond, false},
		spanSpec{2, "POST /pay", 10, 900 * time.Millisecond, true},
	))
	s.AppendTraces(rootSpans("search",
		spanSpec{3, "GET /search", 20, 50 * time.Millisecond, false},
	))
	return NewEngine(s)
}

func names(traces []TraceEntry) []string {
	var result []string
	for _, t := range traces {
		result = append(result, t.Root.Name)
	}
	return result
}

func TestListTracesFilters(t *testing.T) {
	e := newTraceEngine(t)
	tests := []struct {
		name string
		opts ListTracesOptions
		want []string
	}{
		{"all, newest first", ListTracesOptions{}, []string{"GET /search", "POST /pay", "GET /cart"}},
		{"from", ListTracesOptions{From: at(5)}, []string{"GET /search", "POST /pay"}},
		{"to", ListTracesOptions{To: at(5)}, []string{"GET /cart"}},
		{"service", ListTracesOptions{Services: []string{"search"}}, []string{"GET /search"}},
		{"errors", ListTracesOptions{Status: ErrorTraces}, []string{"POST /pay"}},
		{"ok", ListTracesOptions{Status: OKTraces}, []string{"GET /search", "GET /cart"}},
		{"min duration", ListTracesOptions{MinDuration: 40 * time.Millisecond}, []string{"GET /search", "POST /pay"}},
		{"query: operation", ListTracesOptions{Query: "cart"}, []string{"GET /cart"}},
		{"query: service", ListTracesOptions{Query: "SEARCH"}, []string{"GET /search"}},
		{"query: trace ID", ListTracesOptions{Query: "ab" + strings.Repeat("00", 14) + "02"}, []string{"POST /pay"}},
		{"query: trace ID prefix", ListTracesOptions{Query: "ab00"}, []string{"GET /search", "POST /pay", "GET /cart"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			traces, total := e.ListTraces(tt.opts)
			assert.Equal(t, tt.want, names(traces))
			assert.Equal(t, len(tt.want), total)
		})
	}
}

func TestListTracesLimitKeepsNewestAndCountsAll(t *testing.T) {
	traces, total := newTraceEngine(t).ListTraces(ListTracesOptions{Limit: 2})
	assert.Equal(t, []string{"GET /search", "POST /pay"}, names(traces))
	assert.Equal(t, 3, total)
}

func TestTraceLookup(t *testing.T) {
	e := newTraceEngine(t)
	spans, _, err := e.Trace("AB000000000000000000000000000001", nil)
	require.NoError(t, err, "trace IDs are case-insensitive")
	assert.Equal(t, "GET /cart", spans[0].Name)

	_, _, err = e.Trace("ff000000000000000000000000000001", nil)
	assert.ErrorIs(t, err, ErrTraceNotFound)
}

func TestListTracesKeepsLongTracesOverlappingTheRange(t *testing.T) {
	s, err := store.New(10, 10, 100)
	require.NoError(t, err)
	// Started 20 minutes before the range, failed inside it.
	s.AppendTraces(rootSpans("worker", spanSpec{1, "reconcile orders", 0, 20 * time.Minute, true}))
	s.AppendTraces(rootSpans("worker", spanSpec{2, "finished before the range", 0, time.Minute, false}))

	traces, _ := NewEngine(s).ListTraces(ListTracesOptions{From: at(19 * 60)})
	assert.Equal(t, []string{"reconcile orders"}, names(traces))
}

func TestOKTracesExcludeIncompleteOnes(t *testing.T) {
	s, err := store.New(10, 10, 100)
	require.NoError(t, err)
	s.AppendTraces(rootSpans("worker", spanSpec{1, "complete", 0, time.Second, false}))
	orphan := rootSpans("worker", spanSpec{2, "batch of a job that never reported", 0, time.Second, false})
	orphan[0].ScopeSpans[0].Spans[0].ParentSpanId = spanID(99)
	s.AppendTraces(orphan)

	traces, _ := NewEngine(s).ListTraces(ListTracesOptions{Status: OKTraces})
	assert.Equal(t, []string{"complete"}, names(traces))
}

func TestInterruptedTraces(t *testing.T) {
	s, err := store.New(10, 10, 100)
	require.NoError(t, err)
	// A job whose root span never arrived: its batches ended at 10 s and 20 s.
	job := rootSpans("worker", spanSpec{1, "batch 1", 0, 10 * time.Second, false}, spanSpec{1, "batch 2", 10, 10 * time.Second, false})
	for i, span := range job[0].ScopeSpans[0].Spans {
		span.SpanId = spanID(byte(10 + i))
		span.ParentSpanId = spanID(99)
	}
	s.AppendTraces(job)
	// A complete trace of the same service, and an incomplete one of another service.
	s.AppendTraces(rootSpans("worker", spanSpec{2, "complete", 0, time.Second, false}))
	other := rootSpans("gateway", spanSpec{3, "other service", 0, time.Second, false})
	other[0].ScopeSpans[0].Spans[0].ParentSpanId = spanID(98)
	s.AppendTraces(other)
	e := NewEngine(s)

	crash := ProcessExit{Service: "worker", At: at(25), Crashed: true, Reason: "exit status 3"}
	byName := func(opts ListTracesOptions) map[string][]ProcessExit {
		traces, _ := e.ListTraces(opts)
		result := map[string][]ProcessExit{}
		for _, t := range traces {
			result[t.Root.Name] = t.Interruptions
		}
		return result
	}

	got := byName(ListTracesOptions{Exits: []ProcessExit{crash}})
	assert.Equal(t, []ProcessExit{crash}, got["batch 1"], "the incomplete job of the crashed service")
	assert.Empty(t, got["complete"], "complete traces weren't cut short")
	assert.Empty(t, got["other service"], "the crashed service had no part in it")

	assert.Contains(t, byName(ListTracesOptions{Exits: []ProcessExit{crash}, Status: ErrorTraces}), "batch 1",
		"interrupted traces count as failed")
	assert.NotContains(t, byName(ListTracesOptions{Exits: []ProcessExit{crash}, Status: OKTraces}), "batch 1")

	tooLate := ProcessExit{Service: "worker", At: at(20).Add(interruptionWindow + time.Second), Crashed: true}
	assert.Empty(t, byName(ListTracesOptions{Exits: []ProcessExit{tooLate}})["batch 1"], "long after the trace's last span")
	tooEarly := ProcessExit{Service: "worker", At: at(-1), Crashed: true}
	assert.Empty(t, byName(ListTracesOptions{Exits: []ProcessExit{tooEarly}})["batch 1"], "before the trace started")

	traceID := "ab" + strings.Repeat("00", 14) + "01"
	_, interruptions, err := e.Trace(traceID, []ProcessExit{crash})
	require.NoError(t, err)
	assert.Equal(t, []ProcessExit{crash}, interruptions, "the trace detail reports it too")
}
