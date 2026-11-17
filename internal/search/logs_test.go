package search

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/localdev-build/localdev/internal/models"
	"github.com/localdev-build/localdev/internal/store"

	commonv1pb "go.opentelemetry.io/proto/otlp/common/v1"
	logsv1pb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcev1pb "go.opentelemetry.io/proto/otlp/resource/v1"
)

type logSpec struct {
	service  string
	second   int
	severity logsv1pb.SeverityNumber
	message  string
	trace    byte // 0: not in a trace
	attrs    map[string]string
}

func newLogEngine(t *testing.T, logs ...logSpec) *Engine {
	t.Helper()
	s, err := store.New(100, 10, 10)
	require.NoError(t, err)
	for _, l := range logs {
		record := &logsv1pb.LogRecord{
			TimeUnixNano:   uint64(at(l.second).UnixNano()),
			SeverityNumber: l.severity,
			Body:           &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: l.message}},
		}
		if l.trace != 0 {
			record.TraceId, record.SpanId = traceID(l.trace), spanID(1)
		}
		for k, v := range l.attrs {
			record.Attributes = append(record.Attributes, &commonv1pb.KeyValue{Key: k, Value: &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: v}}})
		}
		s.AppendLogs([]*logsv1pb.ResourceLogs{{
			Resource: &resourcev1pb.Resource{Attributes: []*commonv1pb.KeyValue{{
				Key: "service.name", Value: &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: l.service}},
			}}},
			ScopeLogs: []*logsv1pb.ScopeLogs{{LogRecords: []*logsv1pb.LogRecord{record}}},
		}})
	}
	return NewEngine(s)
}

func messages(logs []models.Logline) []string {
	var result []string
	for _, l := range logs {
		result = append(result, l.Message)
	}
	return result
}

func TestSearchLogsFilters(t *testing.T) {
	e := newLogEngine(t,
		logSpec{"gateway", 0, logsv1pb.SeverityNumber_SEVERITY_NUMBER_INFO, "request served", 1, nil},
		logSpec{"gateway", 10, logsv1pb.SeverityNumber_SEVERITY_NUMBER_ERROR, "upstream timed out", 1, map[string]string{"route": "/checkout"}},
		logSpec{"worker", 20, logsv1pb.SeverityNumber_SEVERITY_NUMBER_WARN, "card declined", 2, nil},
		logSpec{"worker", 30, logsv1pb.SeverityNumber_SEVERITY_NUMBER_INFO, "order completed", 0, nil},
	)
	tests := []struct {
		name string
		opts SearchLogsOptions
		want []string
	}{
		{"all, newest first", SearchLogsOptions{}, []string{"order completed", "card declined", "upstream timed out", "request served"}},
		{"levels", SearchLogsOptions{Levels: []models.LogLevel{models.Warn, models.Error}}, []string{"card declined", "upstream timed out"}},
		{"services", SearchLogsOptions{Services: []string{"worker"}}, []string{"order completed", "card declined"}},
		{"trace", SearchLogsOptions{TraceID: models.TraceID(traceID(1))}, []string{"upstream timed out", "request served"}},
		{"query in the message, any case", SearchLogsOptions{Query: "TIMED"}, []string{"upstream timed out"}},
		{"query in an attribute value", SearchLogsOptions{Query: "/checkout"}, []string{"upstream timed out"}},
		{"from", SearchLogsOptions{From: at(15)}, []string{"order completed", "card declined"}},
		{"until", SearchLogsOptions{Until: at(15)}, []string{"upstream timed out", "request served"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs, total, err := e.SearchLogs(tt.opts)
			require.NoError(t, err)
			assert.Equal(t, tt.want, messages(logs))
			assert.Equal(t, len(tt.want), total)
		})
	}
}

func TestSearchLogsLimitKeepsNewestAndCountsAll(t *testing.T) {
	e := newLogEngine(t,
		logSpec{"api", 0, logsv1pb.SeverityNumber_SEVERITY_NUMBER_INFO, "first", 0, nil},
		logSpec{"api", 1, logsv1pb.SeverityNumber_SEVERITY_NUMBER_INFO, "second", 0, nil},
		logSpec{"api", 2, logsv1pb.SeverityNumber_SEVERITY_NUMBER_INFO, "third", 0, nil},
	)
	logs, total, err := e.SearchLogs(SearchLogsOptions{Limit: 2})
	require.NoError(t, err)
	assert.Equal(t, []string{"third", "second"}, messages(logs))
	assert.Equal(t, 3, total)
}
