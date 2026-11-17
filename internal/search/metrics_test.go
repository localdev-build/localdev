package search

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/localdev-build/localdev/internal/store"

	commonv1pb "go.opentelemetry.io/proto/otlp/common/v1"
	metricsv1pb "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcev1pb "go.opentelemetry.io/proto/otlp/resource/v1"
)

var t0 = time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)

func at(seconds int) time.Time { return t0.Add(time.Duration(seconds) * time.Second) }

func f(v float64) *float64 { return &v }

// values returns *field of each point, with nil as NaN, so whole series compare in one assert.
func values(points []PointData, field func(PointData) *float64) []float64 {
	result := make([]float64, len(points))
	for i, p := range points {
		if v := field(p); v != nil {
			result[i] = *v
		} else {
			result[i] = math.NaN()
		}
	}
	return result
}

func assertValues(t *testing.T, want []float64, got []float64, msg string) {
	t.Helper()
	require.Len(t, got, len(want), msg)
	for i := range want {
		if math.IsNaN(want[i]) {
			assert.True(t, math.IsNaN(got[i]), "%s[%d] = %v, want unknown", msg, i, got[i])
		} else {
			assert.InDelta(t, want[i], got[i], 1e-9, "%s[%d]", msg, i)
		}
	}
}

var unknown = math.NaN()

func TestCumulativeCounterRates(t *testing.T) {
	start, restart := at(-60), at(25)
	points := counterPoints([]store.MetricPoint{
		{StartTime: start, Time: at(0), Value: 10},
		{StartTime: start, Time: at(10), Value: 30},
		{StartTime: start, Time: at(20), Value: 30},
		// The service restarted at 25 s; the counter starts again from zero.
		{StartTime: restart, Time: at(30), Value: 5},
		// A reset without a start time: the value dropped.
		{Time: at(40), Value: 2},
	}, store.CumulativeTemporality)

	assertValues(t, []float64{10, 30, 30, 5, 2}, values(points, func(p PointData) *float64 { return p.Value }), "value")
	assertValues(t, []float64{unknown, 20, 0, 5, 2}, values(points, func(p PointData) *float64 { return p.Increase }), "increase")
	assertValues(t, []float64{unknown, 2, 0, 1, 0.2}, values(points, func(p PointData) *float64 { return p.Rate }), "rate")
}

func TestDeltaCounterRates(t *testing.T) {
	points := counterPoints([]store.MetricPoint{
		{StartTime: at(0), Time: at(10), Value: 20},
		{StartTime: at(10), Time: at(20), Value: 10},
		// No start time: the interval is taken from the previous point.
		{Time: at(25), Value: 10},
	}, store.DeltaTemporality)

	assertValues(t, []float64{20, 30, 40}, values(points, func(p PointData) *float64 { return p.Value }), "total")
	assertValues(t, []float64{20, 10, 10}, values(points, func(p PointData) *float64 { return p.Increase }), "increase")
	assertValues(t, []float64{2, 1, 2}, values(points, func(p PointData) *float64 { return p.Rate }), "rate")
}

func TestUpDownCounterAndGaugeValues(t *testing.T) {
	deltas := []store.MetricPoint{{Time: at(0), Value: 3}, {Time: at(10), Value: -1}, {Time: at(20), Value: math.Inf(1)}}
	assertValues(t, []float64{3, 2, unknown}, values(valuePoints(deltas, true), func(p PointData) *float64 { return p.Value }), "delta up-down counter")
	assertValues(t, []float64{3, -1, unknown}, values(valuePoints(deltas, false), func(p PointData) *float64 { return p.Value }), "gauge")
}

func TestCumulativeHistogramIntervals(t *testing.T) {
	start := at(-60)
	bounds := []float64{10, 20}
	points := histogramPoints([]store.MetricPoint{
		{StartTime: start, Time: at(0), Count: 10, Sum: f(100), Min: f(1), Max: f(19), Bounds: bounds, Counts: []uint64{5, 5, 0}},
		{StartTime: start, Time: at(10), Count: 30, Sum: f(500), Min: f(1), Max: f(40), Bounds: bounds, Counts: []uint64{5, 15, 10}},
		{StartTime: start, Time: at(20), Count: 30, Sum: f(500), Min: f(1), Max: f(40), Bounds: bounds, Counts: []uint64{5, 15, 10}},
		// Reset: fewer observations than before. The point covers its own interval.
		{StartTime: at(25), Time: at(30), Count: 2, Sum: f(30), Min: f(12), Max: f(18), Bounds: bounds, Counts: []uint64{0, 2, 0}},
	}, store.CumulativeTemporality)

	counts := make([]uint64, len(points))
	for i, p := range points {
		counts[i] = *p.Count
	}
	assert.Equal(t, []uint64{10, 20, 0, 2}, counts)
	assertValues(t, []float64{10, 20, unknown, 15}, values(points, func(p PointData) *float64 { return p.Avg }), "avg")
	// Min and Max of a cumulative histogram cover all time: only kept where the point is its own interval.
	assertValues(t, []float64{19, unknown, unknown, 18}, values(points, func(p PointData) *float64 { return p.Max }), "max")
	assert.Equal(t, []uint64{0, 10, 10}, points[1].Counts, "buckets of the interval")

	// Interval 2: 10 values in (10,20], 10 above 20.
	assert.InDelta(t, 20, *points[1].P50, 1e-9)
	assert.InDelta(t, 20, *points[1].P95, 1e-9, "no max for the interval: the overflow bucket is estimated at the highest bound")
	assert.Nil(t, points[2].P50, "no observations, no percentiles")
	// Reset point: 2 values in (10,20], clamped to [min 12, max 18].
	assert.InDelta(t, 15, *points[3].P50, 1e-9)
}

func TestDeltaHistogramKeepsMinMax(t *testing.T) {
	points := histogramPoints([]store.MetricPoint{
		{Time: at(10), Count: 4, Sum: f(40), Min: f(2), Max: f(30), Bounds: []float64{10}, Counts: []uint64{2, 2}},
	}, store.DeltaTemporality)
	assert.Equal(t, 2.0, *points[0].Min)
	assert.Equal(t, 30.0, *points[0].Max)
	// Upper half: values in (10, 30]; p95 = 10 + 20 × (3.8 − 2) / 2.
	assert.InDelta(t, 28, *points[0].P95, 1e-9)
}

func TestBucketQuantile(t *testing.T) {
	tests := []struct {
		name     string
		q        float64
		bounds   []float64
		counts   []uint64
		min, max *float64
		want     *float64
	}{
		{"middle of a bucket", 0.5, []float64{10, 20, 30}, []uint64{0, 10, 0, 0}, nil, nil, f(15)},
		{"first bucket starts at 0", 0.5, []float64{10}, []uint64{10, 0}, nil, nil, f(5)},
		{"first bucket starts at min", 0.5, []float64{10, 20}, []uint64{10, 0, 0}, f(4), nil, f(7)},
		{"overflow without max: highest bound", 0.5, []float64{10}, []uint64{0, 10}, nil, nil, f(10)},
		{"overflow up to max", 0.5, []float64{10}, []uint64{0, 10}, nil, f(50), f(30)},
		{"negative first bucket without min: its bound", 0.5, []float64{-5, 0}, []uint64{4, 0, 0}, nil, nil, f(-5)},
		{"single bucket with min and max", 0.5, nil, []uint64{4}, f(1), f(3), f(2)},
		{"single bucket without min", 0.5, nil, []uint64{4}, nil, nil, nil},
		{"p99 across buckets", 0.99, []float64{100, 200}, []uint64{90, 10, 0}, nil, nil, f(190)},
		{"no observations", 0.5, []float64{10}, []uint64{0, 0}, nil, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := bucketQuantile(tt.q, tt.bounds, tt.counts, tt.min, tt.max)
			if tt.want == nil {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			assert.InDelta(t, *tt.want, *got, 1e-9)
		})
	}
}

func TestSummaryPoints(t *testing.T) {
	points := summaryPoints([]store.MetricPoint{{
		Time: at(0), Count: 4, Sum: f(10),
		Quantiles: []store.Quantile{{Quantile: 0.5, Value: 2}, {Quantile: 0.99, Value: math.NaN()}},
	}})
	assert.Equal(t, 2.5, *points[0].Avg)
	assert.Equal(t, []store.Quantile{{Quantile: 0.5, Value: 2}}, points[0].Quantiles, "non-finite quantiles dropped")
}

func TestMetricDataTrimsToRangeWithBaseline(t *testing.T) {
	s, err := store.New(10, 100, 10)
	require.NoError(t, err)
	var dataPoints []*metricsv1pb.NumberDataPoint
	for i, value := range []int64{0, 10, 30} {
		dataPoints = append(dataPoints, &metricsv1pb.NumberDataPoint{
			StartTimeUnixNano: uint64(at(-1).UnixNano()),
			TimeUnixNano:      uint64(at(10 * i).UnixNano()),
			Value:             &metricsv1pb.NumberDataPoint_AsInt{AsInt: value},
		})
	}
	s.AppendMetrics([]*metricsv1pb.ResourceMetrics{{
		Resource: &resourcev1pb.Resource{Attributes: []*commonv1pb.KeyValue{{
			Key: "service.name", Value: &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: "api"}},
		}}},
		ScopeMetrics: []*metricsv1pb.ScopeMetrics{{Metrics: []*metricsv1pb.Metric{{
			Name: "requests",
			Data: &metricsv1pb.Metric_Sum{Sum: &metricsv1pb.Sum{
				IsMonotonic:            true,
				AggregationTemporality: metricsv1pb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE,
				DataPoints:             dataPoints,
			}},
		}}}},
	}})

	engine := NewEngine(s)
	data, err := engine.MetricData(MetricDataOptions{Service: "api", Name: "requests", From: at(5)})
	require.NoError(t, err)
	assert.Equal(t, store.CounterKind, data.Metric.Kind)
	require.Len(t, data.Series, 1)
	points := data.Series[0].Points
	require.Len(t, points, 2, "the point before From is used as a baseline, not returned")
	assertValues(t, []float64{1, 2}, values(points, func(p PointData) *float64 { return p.Rate }), "rate")

	data, err = engine.MetricData(MetricDataOptions{Service: "api", Name: "requests", From: at(100)})
	require.NoError(t, err)
	assert.Empty(t, data.Series, "series without points in the range are left out")

	_, err = engine.MetricData(MetricDataOptions{Service: "api", Name: "nope"})
	assert.ErrorIs(t, err, ErrMetricNotFound)
}
