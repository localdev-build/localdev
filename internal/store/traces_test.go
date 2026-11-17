package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	commonv1pb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcev1pb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracesv1pb "go.opentelemetry.io/proto/otlp/trace/v1"
)

// id returns an ID of size bytes whose last byte is n (so IDs are easy to read in tests).
func id(size int, n byte) []byte {
	b := make([]byte, size)
	b[size-1] = n
	return b
}

type testSpan struct {
	trace, span, parent byte // 0 parent: a root span
	name                string
	start, end          time.Duration // after t0
	err                 bool
}

func resourceSpans(service string, spans ...testSpan) []*tracesv1pb.ResourceSpans {
	var protoSpans []*tracesv1pb.Span
	for _, s := range spans {
		p := &tracesv1pb.Span{
			TraceId:           id(16, s.trace),
			SpanId:            id(8, s.span),
			Name:              s.name,
			Kind:              tracesv1pb.Span_SPAN_KIND_SERVER,
			StartTimeUnixNano: protoTime(t0.Add(s.start)),
			EndTimeUnixNano:   protoTime(t0.Add(s.end)),
			Attributes:        attrs("http.route", "/"+s.name),
		}
		if s.parent != 0 {
			p.ParentSpanId = id(8, s.parent)
		}
		if s.err {
			p.Status = &tracesv1pb.Status{Code: tracesv1pb.Status_STATUS_CODE_ERROR, Message: "boom"}
		}
		protoSpans = append(protoSpans, p)
	}
	return []*tracesv1pb.ResourceSpans{{
		Resource: &resourcev1pb.Resource{Attributes: attrs("service.name", service, "service.version", "1.2.3")},
		ScopeSpans: []*tracesv1pb.ScopeSpans{{
			Scope: &commonv1pb.InstrumentationScope{Name: "otelhttp"},
			Spans: protoSpans,
		}},
	}}
}

func traceIDHex(n byte) string { return "000000000000000000000000000000" + hex2(n) }
func spanIDHex(n byte) string  { return "00000000000000" + hex2(n) }
func hex2(n byte) string       { return string("0123456789abcdef"[n>>4]) + string("0123456789abcdef"[n&15]) }

func TestTraceAssembledAcrossExportsAndServices(t *testing.T) {
	s := newTraceStore(100)
	// The child from "two" arrives before the root from "one", in another export.
	s.append(resourceSpans("two", testSpan{trace: 1, span: 2, parent: 1, name: "roll", start: 10 * time.Millisecond, end: 40 * time.Millisecond, err: true}))
	s.append(resourceSpans("one", testSpan{trace: 1, span: 1, name: "job", start: 0, end: 50 * time.Millisecond}))

	summaries := s.summaries()
	require.Len(t, summaries, 1)
	summary := summaries[0]
	assert.Equal(t, traceIDHex(1), summary.TraceID)
	assert.Equal(t, "job", summary.Root.Name)
	assert.Equal(t, "one", summary.Root.Service)
	assert.False(t, summary.RootMissing)
	assert.Equal(t, 2, summary.SpanCount)
	assert.Equal(t, 1, summary.ErrorCount)
	assert.Equal(t, []string{"one", "two"}, summary.Services)
	assert.Equal(t, 50*time.Millisecond, summary.End.Sub(summary.Start))

	spans, ok := s.trace(traceIDHex(1))
	require.True(t, ok)
	require.Len(t, spans, 2)
	assert.Equal(t, "job", spans[0].Name, "sorted by start time")
	child := spans[1]
	assert.Equal(t, spanIDHex(2), child.SpanID)
	assert.Equal(t, spanIDHex(1), child.ParentSpanID)
	assert.Equal(t, ServerSpanKind, child.Kind)
	assert.Equal(t, ErrorSpanStatus, child.Status)
	assert.Equal(t, "boom", child.StatusMessage)
	assert.Equal(t, "otelhttp", child.Scope)
	assert.Equal(t, "/roll", child.Attributes["http.route"])
	assert.Equal(t, "1.2.3", child.Resource["service.version"])
}

func TestTraceWithoutRootYet(t *testing.T) {
	s := newTraceStore(100)
	s.append(resourceSpans("two",
		testSpan{trace: 1, span: 3, parent: 1, name: "late-child", start: 20 * time.Millisecond, end: 30 * time.Millisecond},
		testSpan{trace: 1, span: 2, parent: 1, name: "early-child", start: 10 * time.Millisecond, end: 30 * time.Millisecond},
	))

	summary := s.summaries()[0]
	assert.True(t, summary.RootMissing)
	assert.Equal(t, "early-child", summary.Root.Name, "the earliest span stands in for the root")

	s.append(resourceSpans("one", testSpan{trace: 1, span: 1, name: "job", start: 0, end: 50 * time.Millisecond}))
	summary = s.summaries()[0]
	assert.False(t, summary.RootMissing)
	assert.Equal(t, "job", summary.Root.Name)
}

func TestFullTraceBufferEvictsWholeTraces(t *testing.T) {
	s := newTraceStore(3)
	s.append(resourceSpans("one",
		testSpan{trace: 1, span: 1, name: "a1", start: 0, end: time.Millisecond},
		testSpan{trace: 1, span: 2, parent: 1, name: "a2", start: 0, end: time.Millisecond},
		testSpan{trace: 2, span: 3, name: "b1", start: time.Second, end: time.Second + time.Millisecond},
	))
	require.Len(t, s.summaries(), 2)

	// Overwrites trace 1's oldest span: trace 1 goes whole, though a2 is still in the buffer.
	s.append(resourceSpans("one", testSpan{trace: 2, span: 4, parent: 3, name: "b2", start: time.Second, end: time.Second}))
	summaries := s.summaries()
	require.Len(t, summaries, 1)
	assert.Equal(t, traceIDHex(2), summaries[0].TraceID)
	_, ok := s.trace(traceIDHex(1))
	assert.False(t, ok)

	// A late span of the evicted trace starts a new, partial trace. Appending it overwrites the
	// evicted trace's leftover span (a2), which must not evict the new trace.
	s.append(resourceSpans("one", testSpan{trace: 1, span: 5, parent: 1, name: "a3", start: 0, end: time.Millisecond}))
	spans, ok := s.trace(traceIDHex(1))
	require.True(t, ok)
	assert.Len(t, spans, 1)
	assert.True(t, s.summaries()[1].RootMissing)
	assert.Equal(t, uint(3), s.spans.Count(), "the buffer never grows")
}

func TestSpansWithInvalidIDsAreDropped(t *testing.T) {
	s := newTraceStore(10)
	batch := resourceSpans("one", testSpan{trace: 1, span: 1, name: "ok"}, testSpan{trace: 2, span: 2, name: "zero trace ID"})
	batch[0].ScopeSpans[0].Spans[1].TraceId = make([]byte, 16)
	s.append(batch)

	summaries := s.summaries()
	require.Len(t, summaries, 1)
	assert.Equal(t, "ok", summaries[0].Root.Name)
}

func TestTraceSummariesNewestFirst(t *testing.T) {
	s := newTraceStore(10)
	s.append(resourceSpans("one",
		testSpan{trace: 1, span: 1, name: "old", start: 0, end: time.Millisecond},
		testSpan{trace: 2, span: 2, name: "new", start: time.Minute, end: time.Minute},
	))
	summaries := s.summaries()
	assert.Equal(t, "new", summaries[0].Root.Name)
	assert.Equal(t, "old", summaries[1].Root.Name)
}
