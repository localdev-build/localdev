package api

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/localdev-build/localdev/internal/project"
	"github.com/localdev-build/localdev/internal/search"
	"github.com/localdev-build/localdev/internal/store"

	commonv1pb "go.opentelemetry.io/proto/otlp/common/v1"
	logsv1pb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcev1pb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracesv1pb "go.opentelemetry.io/proto/otlp/trace/v1"
)

const (
	testTraceID = "0102030405060708090a0b0c0d0e0f10"
	rootSpanID  = "1111111111111111"
	childSpanID = "2222222222222222"
)

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b := make([]byte, len(s)/2)
	for i := range b {
		v, err := strconv.ParseUint(s[2*i:2*i+2], 16, 8)
		require.NoError(t, err)
		b[i] = byte(v)
	}
	return b
}

func serviceResource(name string) *resourcev1pb.Resource {
	return &resourcev1pb.Resource{Attributes: []*commonv1pb.KeyValue{{
		Key: "service.name", Value: &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: name}},
	}}}
}

func newTracesTestServer(t *testing.T) (*WebServer, time.Time) {
	t.Helper()
	s, err := store.New(10, 10, 100)
	require.NoError(t, err)
	t0 := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)

	s.AppendTraces([]*tracesv1pb.ResourceSpans{{
		Resource: serviceResource("one"),
		ScopeSpans: []*tracesv1pb.ScopeSpans{{Spans: []*tracesv1pb.Span{
			{
				TraceId: mustHex(t, testTraceID), SpanId: mustHex(t, rootSpanID), Name: "process-job",
				Kind:              tracesv1pb.Span_SPAN_KIND_INTERNAL,
				StartTimeUnixNano: uint64(t0.UnixNano()), EndTimeUnixNano: uint64(t0.Add(25 * time.Millisecond).UnixNano()),
			},
			{
				TraceId: mustHex(t, testTraceID), SpanId: mustHex(t, childSpanID), ParentSpanId: mustHex(t, rootSpanID),
				Name: "GET", Kind: tracesv1pb.Span_SPAN_KIND_CLIENT,
				StartTimeUnixNano: uint64(t0.Add(5 * time.Millisecond).UnixNano()), EndTimeUnixNano: uint64(t0.Add(15 * time.Millisecond).UnixNano()),
				Status: &tracesv1pb.Status{Code: tracesv1pb.Status_STATUS_CODE_ERROR, Message: "500 Internal Server Error"},
				Events: []*tracesv1pb.Span_Event{{Name: "exception", TimeUnixNano: uint64(t0.Add(14 * time.Millisecond).UnixNano())}},
			},
		}}},
	}})
	s.AppendLogs([]*logsv1pb.ResourceLogs{{
		Resource: serviceResource("one"),
		ScopeLogs: []*logsv1pb.ScopeLogs{{LogRecords: []*logsv1pb.LogRecord{{
			TimeUnixNano: uint64(t0.UnixNano()),
			Body:         &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: "inside the job"}},
			TraceId:      mustHex(t, testTraceID),
			SpanId:       mustHex(t, rootSpanID),
		}, {
			TimeUnixNano: uint64(t0.UnixNano()),
			Body:         &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: "outside any trace"}},
		}}}},
	}})

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return NewWebServer(ctx, "test", "localhost:2345", search.NewEngine(s), embed.FS{}, nil), t0
}

func TestListTracesEndpoint(t *testing.T) {
	server, t0 := newTracesTestServer(t)

	rec := get(t, server, "/api/project/traces", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body struct {
		Traces []map[string]any `json:"traces"`
		Total  int              `json:"total"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(t, body.Traces, 1)
	assert.Equal(t, 1, body.Total)
	trace := body.Traces[0]
	assert.Equal(t, testTraceID, trace["traceId"])
	assert.Equal(t, "process-job", trace["rootName"])
	assert.Equal(t, "one", trace["rootService"])
	assert.NotContains(t, trace, "rootMissing")
	assert.Equal(t, t0.Format(time.RFC3339), trace["start"])
	assert.Equal(t, 25.0, trace["durationMs"])
	assert.Equal(t, 2.0, trace["spanCount"])
	assert.Equal(t, 1.0, trace["errorCount"])
	assert.Equal(t, []any{"one"}, trace["services"])

	rec = get(t, server, "/api/project/traces", url.Values{"status": {"ok"}})
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Empty(t, body.Traces, "the trace has an error span")
}

func TestListTracesEndpointRejectsBadParameters(t *testing.T) {
	server, _ := newTracesTestServer(t)
	for _, query := range []url.Values{
		{"status": {"failed"}},
		{"limit": {"0"}},
		{"limit": {"5000"}},
		{"minDuration": {"slow"}},
		{"from": {"yesterday"}},
	} {
		rec := get(t, server, "/api/project/traces", query)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "%v: %s", query, rec.Body.String())
	}
}

func TestGetTraceEndpoint(t *testing.T) {
	server, t0 := newTracesTestServer(t)

	rec := get(t, server, "/api/project/traces/"+testTraceID, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body struct {
		TraceID string           `json:"traceId"`
		Spans   []map[string]any `json:"spans"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, testTraceID, body.TraceID)
	require.Len(t, body.Spans, 2)

	root, child := body.Spans[0], body.Spans[1]
	assert.Equal(t, rootSpanID, root["spanId"])
	assert.NotContains(t, root, "parentSpanId", "a root span has no parent")
	assert.Equal(t, "internal", root["kind"])
	assert.Equal(t, "unset", root["status"])
	assert.Equal(t, rootSpanID, child["parentSpanId"])
	assert.Equal(t, "client", child["kind"])
	assert.Equal(t, "error", child["status"])
	assert.Equal(t, "500 Internal Server Error", child["statusMessage"])
	assert.Equal(t, 10.0, child["durationMs"])
	assert.Equal(t, t0.Add(5*time.Millisecond).Format(time.RFC3339Nano), child["start"])
	assert.Equal(t, "one", child["resource"].(map[string]any)["service.name"])
	events := child["events"].([]any)
	require.Len(t, events, 1)
	assert.Equal(t, "exception", events[0].(map[string]any)["name"])

	rec = get(t, server, "/api/project/traces/ffffffffffffffffffffffffffffffff", nil)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestLogsCarryTraceAndSpanIDs(t *testing.T) {
	server, t0 := newTracesTestServer(t)
	rec := get(t, server, "/api/project/logs", url.Values{
		"from": {strconv.FormatInt(t0.Add(-time.Minute).UnixMilli(), 10)},
		"to":   {strconv.FormatInt(t0.Add(time.Minute).UnixMilli(), 10)},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body struct {
		Logs []map[string]any `json:"logs"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	byMessage := map[string]map[string]any{}
	for _, l := range body.Logs {
		byMessage[l["message"].(string)] = l
	}
	require.Contains(t, byMessage, "inside the job")
	assert.Equal(t, testTraceID, byMessage["inside the job"]["trace_id"])
	assert.Equal(t, rootSpanID, byMessage["inside the job"]["span_id"])
	assert.NotContains(t, byMessage["outside any trace"], "trace_id")
}

func TestTracesReportServiceCrashes(t *testing.T) {
	s, err := store.New(10, 10, 100)
	require.NoError(t, err)
	t0 := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	// A batch of a job whose own span never arrived: its process died.
	s.AppendTraces([]*tracesv1pb.ResourceSpans{{
		Resource: serviceResource("worker"),
		ScopeSpans: []*tracesv1pb.ScopeSpans{{Spans: []*tracesv1pb.Span{{
			TraceId: mustHex(t, testTraceID), SpanId: mustHex(t, childSpanID), ParentSpanId: mustHex(t, rootSpanID),
			Name:              "reconcile batch 1/4",
			StartTimeUnixNano: uint64(t0.UnixNano()), EndTimeUnixNano: uint64(t0.Add(10 * time.Second).UnixNano()),
		}}}},
	}})
	curator := fakeCurator{services: map[string]project.BinaryStatus{
		"worker":  {State: project.CrashedState, StartedAt: t0.Add(-time.Minute), StoppedAt: t0.Add(25 * time.Second), Err: errors.New("exit status 3")},
		"gateway": {State: project.RunningState, StartedAt: t0.Add(-time.Minute)},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := NewWebServer(ctx, "test", "localhost:2345", search.NewEngine(s), embed.FS{}, curator)

	want := map[string]any{"service": "worker", "at": t0.Add(25 * time.Second).Format(time.RFC3339), "crashed": true, "reason": "exit status 3"}

	rec := get(t, server, "/api/project/traces", url.Values{"status": {"error"}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var list struct {
		Traces []map[string]any `json:"traces"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Len(t, list.Traces, 1, "an interrupted trace counts as failed")
	assert.Equal(t, []any{want}, list.Traces[0]["interruptions"])

	rec = get(t, server, "/api/project/traces/"+testTraceID, nil)
	var detail map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &detail))
	assert.Equal(t, []any{want}, detail["interruptions"])
}
