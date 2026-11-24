package store

import (
	"encoding/binary"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	commonv1pb "go.opentelemetry.io/proto/otlp/common/v1"
	colsv1pb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcev1pb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracesv1pb "go.opentelemetry.io/proto/otlp/trace/v1"
)

// Concurrent OTLP exports from several services must not race on the resource map
// (run with -race), and every service must be recorded.
func TestStoreConcurrentAppendLogs(t *testing.T) {
	s, err := New(1000, 1000, 1000)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := range 8 {
		service := fmt.Sprintf("service-%d", i%3)
		wg.Go(func() {
			for range 50 {
				s.AppendLogs([]*colsv1pb.ResourceLogs{{
					Resource: &resourcev1pb.Resource{Attributes: []*commonv1pb.KeyValue{{
						Key:   "service.name",
						Value: &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: service}},
					}}},
				}})
			}
		})
	}
	wg.Wait()

	if got := len(s.Services()); got != 3 {
		t.Errorf("Services() returned %d services, want 3", got)
	}
}

// Services export logs, metrics and traces while the UI reads them. With buffers this small the
// writers wrap around and evict all the time, so readers see records being overwritten under
// them. Run with -race; the checks after it catch counts that went wrong.
func TestStoreConcurrentWritesAndReads(t *testing.T) {
	const (
		logCapacity    = 64
		metricCapacity = 128
		spanCapacity   = 32
		writers        = 4
		exports        = 200
	)
	s, err := New(logCapacity, metricCapacity, spanCapacity)
	require.NoError(t, err)
	start := time.Now()

	var writing sync.WaitGroup
	for w := range writers {
		service := fmt.Sprintf("service-%d", w)
		writing.Go(func() {
			for i := range exports {
				at := start.Add(time.Duration(i) * time.Millisecond)
				s.AppendLogs([]*colsv1pb.ResourceLogs{{
					Resource: &resourcev1pb.Resource{Attributes: attrs("service.name", service)},
					ScopeLogs: []*colsv1pb.ScopeLogs{{LogRecords: []*colsv1pb.LogRecord{{
						TimeUnixNano: protoTime(at),
						Body:         &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: fmt.Sprintf("export %d", i)}},
					}}}},
				}})
				s.AppendMetrics(resourceMetrics(service, gauge("queue.depth", protoNumber(at, float64(i), "queue", fmt.Sprint(i%3)))))
				s.AppendTraces(twoSpanTrace(service, uint16(w*exports+i+1), at))
			}
		})
	}

	done := make(chan struct{})
	var reading sync.WaitGroup
	for range 4 {
		reading.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				for l := range s.Logs() {
					if l.Service == "" {
						t.Error("a log was read without its service")
						return
					}
				}
				_ = s.LogCount()
				for _, metric := range s.MetricList(time.Time{}, time.Time{}) {
					s.MetricSeries(metric.Service, metric.Name)
				}
				for _, summary := range s.TraceSummaries() {
					s.Trace(summary.TraceID)
				}
				_ = s.Services()
			}
		})
	}

	writing.Wait()
	close(done)
	reading.Wait()

	assert.Equal(t, logCapacity, s.LogCount(), "the log buffer is full, and holds no more than its size")
	logs := 0
	for range s.Logs() {
		logs++
	}
	assert.Equal(t, logCapacity, logs)
	assert.Len(t, s.Services(), writers)
	var spans int
	for _, summary := range s.TraceSummaries() {
		traceSpans, ok := s.Trace(summary.TraceID)
		require.True(t, ok)
		spans += len(traceSpans)
	}
	assert.LessOrEqual(t, spans, spanCapacity, "evicted traces leave no spans behind")
	assert.NotZero(t, spans)
}

// twoSpanTrace is an export of one trace, numbered n (from 1): a root span and its child.
func twoSpanTrace(service string, n uint16, at time.Time) []*tracesv1pb.ResourceSpans {
	traceID := make([]byte, 16)
	binary.BigEndian.PutUint16(traceID[14:], n)
	span := func(spanNumber byte, parent []byte) *tracesv1pb.Span {
		return &tracesv1pb.Span{
			TraceId:           traceID,
			SpanId:            id(8, spanNumber),
			ParentSpanId:      parent,
			Name:              fmt.Sprintf("span %d", spanNumber),
			StartTimeUnixNano: protoTime(at),
			EndTimeUnixNano:   protoTime(at.Add(time.Millisecond)),
		}
	}
	return []*tracesv1pb.ResourceSpans{{
		Resource:   &resourcev1pb.Resource{Attributes: attrs("service.name", service)},
		ScopeSpans: []*tracesv1pb.ScopeSpans{{Spans: []*tracesv1pb.Span{span(1, nil), span(2, id(8, 1))}}},
	}}
}
