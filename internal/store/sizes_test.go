package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	commonv1pb "go.opentelemetry.io/proto/otlp/common/v1"
	logsv1pb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcev1pb "go.opentelemetry.io/proto/otlp/resource/v1"
)

func resourceLogs(service string, messages ...string) []*logsv1pb.ResourceLogs {
	var records []*logsv1pb.LogRecord
	for _, message := range messages {
		records = append(records, &logsv1pb.LogRecord{
			Body: &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: message}},
		})
	}
	return []*logsv1pb.ResourceLogs{{
		Resource:  &resourcev1pb.Resource{Attributes: attrs("service.name", service)},
		ScopeLogs: []*logsv1pb.ScopeLogs{{LogRecords: records}},
	}}
}

// The smallest allowed sizes: every new record overwrites the only one kept.
func TestStoreOfOneRecordEach(t *testing.T) {
	s, err := New(1, 1, 1)
	require.NoError(t, err)

	s.AppendLogs(resourceLogs("api", "first", "second", "third"))
	assert.Equal(t, 1, s.LogCount())

	for i := range 5 {
		s.AppendMetrics(resourceMetrics("api", gauge("load", protoNumber(t0.Add(time.Duration(i)*time.Second), float64(i)))))
	}
	_, series, ok := s.MetricSeries("api", "load")
	require.True(t, ok)
	require.Len(t, series, 1)
	assert.Equal(t, []float64{4}, pointValues(series[0]))

	for i := byte(1); i <= 5; i++ {
		s.AppendTraces(resourceSpans("api", testSpan{trace: i, span: i, name: "op", end: time.Millisecond}))
	}
	summaries := s.TraceSummaries()
	require.Len(t, summaries, 1)
	assert.Equal(t, traceIDHex(5), summaries[0].TraceID)
}
