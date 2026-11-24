package api

import (
	"context"
	"embed"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/localdev-build/localdev/internal/search"
	"github.com/localdev-build/localdev/internal/store"

	commonv1pb "go.opentelemetry.io/proto/otlp/common/v1"
	metricsv1pb "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcev1pb "go.opentelemetry.io/proto/otlp/resource/v1"
)

func newMetricsTestServer(t *testing.T) (*WebServer, time.Time) {
	t.Helper()
	s, err := store.New(10, 100, 10)
	require.NoError(t, err)

	t0 := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	sum := 30.0
	s.AppendMetrics([]*metricsv1pb.ResourceMetrics{{
		Resource: &resourcev1pb.Resource{Attributes: []*commonv1pb.KeyValue{{
			Key: "service.name", Value: &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: "api"}},
		}}},
		ScopeMetrics: []*metricsv1pb.ScopeMetrics{{Metrics: []*metricsv1pb.Metric{
			{
				Name: "http/server/duration", Unit: "ms", Description: "Request duration",
				Data: &metricsv1pb.Metric_Histogram{Histogram: &metricsv1pb.Histogram{
					AggregationTemporality: metricsv1pb.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA,
					DataPoints: []*metricsv1pb.HistogramDataPoint{{
						TimeUnixNano:   uint64(t0.UnixNano()),
						Count:          2,
						Sum:            &sum,
						ExplicitBounds: []float64{10, 20},
						BucketCounts:   []uint64{0, 2, 0},
						Attributes: []*commonv1pb.KeyValue{{
							Key: "http.route", Value: &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: "/users"}},
						}},
					}},
				}},
			},
			{
				Name: "temperature",
				Data: &metricsv1pb.Metric_Gauge{Gauge: &metricsv1pb.Gauge{DataPoints: []*metricsv1pb.NumberDataPoint{{
					TimeUnixNano: uint64(t0.UnixNano()),
					Value:        &metricsv1pb.NumberDataPoint_AsDouble{AsDouble: 21.5},
				}}}},
			},
		}}},
	}})

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return NewWebServer(ctx, "test", "localhost:2345", search.NewEngine(s), embed.FS{}, nil), t0
}

func get(t *testing.T, server *WebServer, path string, query url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "http://localhost:2345"+path+"?"+query.Encode(), nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	return rec
}

func TestListMetricsEndpoint(t *testing.T) {
	server, t0 := newMetricsTestServer(t)

	rec := get(t, server, "/api/project/metrics", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body struct {
		Metrics []map[string]any `json:"metrics"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(t, body.Metrics, 2)

	duration := body.Metrics[0]
	assert.Equal(t, "http/server/duration", duration["name"])
	assert.Equal(t, "api", duration["service"])
	assert.Equal(t, "histogram", duration["type"])
	assert.Equal(t, "delta", duration["temporality"])
	assert.Equal(t, "ms", duration["unit"])
	assert.Equal(t, "Request duration", duration["description"])
	assert.Equal(t, []any{"http.route"}, duration["attributeKeys"])
	assert.Equal(t, 1.0, duration["seriesCount"])
	assert.Equal(t, t0.Format(time.RFC3339), duration["lastPoint"])

	gauge := body.Metrics[1]
	assert.Equal(t, "gauge", gauge["type"])
	assert.NotContains(t, gauge, "temporality", "gauges have no temporality")

	// A range after the last point leaves nothing.
	rec = get(t, server, "/api/project/metrics", url.Values{"from": {"1893456000000"}}) // 2030
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Empty(t, body.Metrics)
}

func TestMetricSeriesEndpoint(t *testing.T) {
	server, t0 := newMetricsTestServer(t)

	rec := get(t, server, "/api/project/metrics/series", url.Values{"service": {"api"}, "name": {"http/server/duration"}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body struct {
		Metric map[string]any `json:"metric"`
		Series []struct {
			Attributes map[string]any   `json:"attributes"`
			Points     []map[string]any `json:"points"`
		} `json:"series"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "histogram", body.Metric["type"])
	require.Len(t, body.Series, 1)
	assert.Equal(t, map[string]any{"http.route": "/users"}, body.Series[0].Attributes)
	point := body.Series[0].Points[0]
	assert.Equal(t, t0.Format(time.RFC3339), point["time"])
	assert.Equal(t, 2.0, point["count"])
	assert.Equal(t, 15.0, point["avg"])
	assert.Equal(t, 15.0, point["p50"])
	assert.Equal(t, []any{10.0, 20.0}, point["bounds"])
	assert.NotContains(t, point, "value", "histograms have no value")
	assert.NotContains(t, point, "min", "unknown values are omitted")
}

func TestMetricSeriesEndpointErrors(t *testing.T) {
	server, _ := newMetricsTestServer(t)

	tests := []struct {
		name  string
		query url.Values
		want  int
	}{
		{"missing name", url.Values{"service": {"api"}}, http.StatusBadRequest},
		{"missing service", url.Values{"name": {"temperature"}}, http.StatusBadRequest},
		{"bad from", url.Values{"service": {"api"}, "name": {"temperature"}, "from": {"yesterday"}}, http.StatusBadRequest},
		{"unknown metric", url.Values{"service": {"api"}, "name": {"nope"}}, http.StatusNotFound},
		{"metric of another service", url.Values{"service": {"web"}, "name": {"temperature"}}, http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := get(t, server, "/api/project/metrics/series", tt.query)
			assert.Equal(t, tt.want, rec.Code, rec.Body.String())
		})
	}
}
