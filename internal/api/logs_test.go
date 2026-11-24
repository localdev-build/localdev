package api

import (
	"context"
	"embed"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/localdev-build/localdev/internal/project"
	"github.com/localdev-build/localdev/internal/search"
	"github.com/localdev-build/localdev/internal/store"

	commonv1pb "go.opentelemetry.io/proto/otlp/common/v1"
	logsv1pb "go.opentelemetry.io/proto/otlp/logs/v1"
)

func newLogsTestServer(t *testing.T) *WebServer {
	t.Helper()
	s, err := store.New(100, 10, 10)
	require.NoError(t, err)
	now := time.Now()
	record := func(ago time.Duration, severity logsv1pb.SeverityNumber, message string) *logsv1pb.LogRecord {
		return &logsv1pb.LogRecord{
			TimeUnixNano:   uint64(now.Add(-ago).UnixNano()),
			SeverityNumber: severity,
			Body:           &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: message}},
		}
	}
	failed := record(time.Minute, logsv1pb.SeverityNumber_SEVERITY_NUMBER_ERROR, "payment failed")
	failed.Attributes = []*commonv1pb.KeyValue{{Key: "order.id", Value: &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_IntValue{IntValue: 42}}}}
	s.AppendLogs([]*logsv1pb.ResourceLogs{{
		Resource: serviceResource("worker"),
		ScopeLogs: []*logsv1pb.ScopeLogs{{LogRecords: []*logsv1pb.LogRecord{
			record(2*time.Hour, logsv1pb.SeverityNumber_SEVERITY_NUMBER_INFO, "started"),
			record(5*time.Minute, logsv1pb.SeverityNumber_SEVERITY_NUMBER_INFO, "order completed"),
			failed,
		}}},
	}})

	curator := fakeCurator{
		services: map[string]project.BinaryStatus{"worker": {State: project.CrashedState}, "gateway": {State: project.RunningState}},
		outputs: map[string]project.ServiceOutput{
			"worker": {Service: "worker", Path: "/tmp/localdev123/worker-err.log", Lines: []string{"panic: boom", "", "goroutine 1 [running]:"}},
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return NewWebServer(ctx, "test", "localhost:2345", search.NewEngine(s), embed.FS{}, curator)
}

type logsBody struct {
	Logs  []map[string]any `json:"logs"`
	Total int              `json:"total"`
}

func listLogs(t *testing.T, server *WebServer, query url.Values) logsBody {
	t.Helper()
	rec := get(t, server, "/api/project/logs", query)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body logsBody
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return body
}

func logMessages(body logsBody) []any {
	var result []any
	for _, l := range body.Logs {
		result = append(result, l["message"])
	}
	return result
}

func TestListLogsFilters(t *testing.T) {
	server := newLogsTestServer(t)

	all := listLogs(t, server, nil)
	assert.Equal(t, []any{"payment failed", "order completed", "started"}, logMessages(all), "no parameters: everything, newest first")

	recent := listLogs(t, server, url.Values{"from": {"10m"}})
	assert.Equal(t, []any{"payment failed", "order completed"}, logMessages(recent), "from as a duration ago")

	errorsOnly := listLogs(t, server, url.Values{"levels": {"error,FATAL"}})
	assert.Equal(t, []any{"payment failed"}, logMessages(errorsOnly))
	assert.Equal(t, map[string]any{"order.id": 42.0}, errorsOnly.Logs[0]["attributes"], "attributes are included")

	byAttribute := listLogs(t, server, url.Values{"q": {"42"}})
	assert.Equal(t, []any{"payment failed"}, logMessages(byAttribute), "q matches attribute values")

	limited := listLogs(t, server, url.Values{"limit": {"1"}})
	assert.Equal(t, []any{"payment failed"}, logMessages(limited))
	assert.Equal(t, 3, limited.Total, "total counts every match, not just the returned ones")
}

func TestListLogsRejectsBadParameters(t *testing.T) {
	server := newLogsTestServer(t)
	for _, query := range []url.Values{
		{"levels": {"loud"}},
		{"limit": {"0"}},
		{"limit": {"20000"}},
		{"from": {"yesterday"}},
	} {
		rec := get(t, server, "/api/project/logs", query)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "%v: %s", query, rec.Body.String())
	}
}

func TestServiceOutputEndpoint(t *testing.T) {
	server := newLogsTestServer(t)

	rec := get(t, server, "/api/project/services/worker/output", url.Values{"tail": {"2"}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "worker", body["service"])
	assert.Equal(t, "stderr", body["stream"], "stderr by default")
	assert.Equal(t, "/tmp/localdev123/worker-err.log", body["path"])
	assert.Equal(t, []any{"", "goroutine 1 [running]:"}, body["lines"])
	assert.Equal(t, true, body["truncated"])

	rec = get(t, server, "/api/project/services/worker/output", url.Values{"stream": {"stdout"}})
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "stdout", body["stream"])

	rec = get(t, server, "/api/project/services/wroker/output", nil)
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Contains(t, rec.Body.String(), `no service \"wroker\"; services are: gateway, worker`)

	for _, query := range []url.Values{{"stream": {"stdin"}}, {"tail": {"0"}}, {"tail": {"99999"}}} {
		rec := get(t, server, "/api/project/services/worker/output", query)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "%v", query)
	}
}
