package store

import (
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	commonv1pb "go.opentelemetry.io/proto/otlp/common/v1"
	metricsv1pb "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcev1pb "go.opentelemetry.io/proto/otlp/resource/v1"
)

var t0 = time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)

func protoTime(t time.Time) uint64 { return uint64(t.UnixNano()) }

func attrs(kv ...string) []*commonv1pb.KeyValue {
	var result []*commonv1pb.KeyValue
	for i := 0; i < len(kv); i += 2 {
		result = append(result, &commonv1pb.KeyValue{
			Key:   kv[i],
			Value: &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: kv[i+1]}},
		})
	}
	return result
}

func resourceMetrics(service string, metrics ...*metricsv1pb.Metric) []*metricsv1pb.ResourceMetrics {
	return []*metricsv1pb.ResourceMetrics{{
		Resource:     &resourcev1pb.Resource{Attributes: attrs("service.name", service)},
		ScopeMetrics: []*metricsv1pb.ScopeMetrics{{Metrics: metrics}},
	}}
}

func gauge(name string, points ...*metricsv1pb.NumberDataPoint) *metricsv1pb.Metric {
	return &metricsv1pb.Metric{Name: name, Data: &metricsv1pb.Metric_Gauge{Gauge: &metricsv1pb.Gauge{DataPoints: points}}}
}

func protoNumber(at time.Time, value float64, attributes ...string) *metricsv1pb.NumberDataPoint {
	return &metricsv1pb.NumberDataPoint{
		TimeUnixNano: protoTime(at),
		Value:        &metricsv1pb.NumberDataPoint_AsDouble{AsDouble: value},
		Attributes:   attrs(attributes...),
	}
}

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := New(10, 100, 10)
	require.NoError(t, err)
	return s
}

func TestMetricKinds(t *testing.T) {
	s := newTestStore(t)
	sum := 12.5
	s.AppendMetrics(resourceMetrics("api",
		gauge("queue.length", protoNumber(t0, 3)),
		&metricsv1pb.Metric{Name: "requests", Unit: "{request}", Description: "Requests served", Data: &metricsv1pb.Metric_Sum{Sum: &metricsv1pb.Sum{
			IsMonotonic:            true,
			AggregationTemporality: metricsv1pb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE,
			DataPoints: []*metricsv1pb.NumberDataPoint{{
				StartTimeUnixNano: protoTime(t0.Add(-time.Minute)),
				TimeUnixNano:      protoTime(t0),
				Value:             &metricsv1pb.NumberDataPoint_AsInt{AsInt: 42},
				Attributes:        attrs("route", "/users"),
			}},
		}}},
		&metricsv1pb.Metric{Name: "connections", Data: &metricsv1pb.Metric_Sum{Sum: &metricsv1pb.Sum{
			AggregationTemporality: metricsv1pb.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA,
			DataPoints:             []*metricsv1pb.NumberDataPoint{protoNumber(t0, -2)},
		}}},
		&metricsv1pb.Metric{Name: "duration", Unit: "ms", Data: &metricsv1pb.Metric_Histogram{Histogram: &metricsv1pb.Histogram{
			AggregationTemporality: metricsv1pb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE,
			DataPoints: []*metricsv1pb.HistogramDataPoint{{
				TimeUnixNano:   protoTime(t0),
				Count:          3,
				Sum:            &sum,
				ExplicitBounds: []float64{5, 10},
				BucketCounts:   []uint64{1, 2, 0},
			}},
		}}},
		&metricsv1pb.Metric{Name: "legacy", Data: &metricsv1pb.Metric_Summary{Summary: &metricsv1pb.Summary{
			DataPoints: []*metricsv1pb.SummaryDataPoint{{
				TimeUnixNano:   protoTime(t0),
				Count:          4,
				Sum:            8,
				QuantileValues: []*metricsv1pb.SummaryDataPoint_ValueAtQuantile{{Quantile: 0.5, Value: 2}},
			}},
		}}},
	))

	byName := map[string]MetricInfo{}
	for _, m := range s.MetricList(time.Time{}, time.Time{}) {
		byName[m.Name] = m
	}
	assert.Equal(t, GaugeKind, byName["queue.length"].Kind)
	assert.Equal(t, CounterKind, byName["requests"].Kind)
	assert.Equal(t, CumulativeTemporality, byName["requests"].Temporality)
	assert.Equal(t, "{request}", byName["requests"].Unit)
	assert.Equal(t, "Requests served", byName["requests"].Description)
	assert.Equal(t, []string{"route"}, byName["requests"].AttributeKeys)
	assert.Equal(t, []string{}, byName["queue.length"].AttributeKeys, "empty, not nil: the API returns [] rather than null")
	assert.Equal(t, UpDownCounterKind, byName["connections"].Kind)
	assert.Equal(t, DeltaTemporality, byName["connections"].Temporality)
	assert.Equal(t, HistogramKind, byName["duration"].Kind)
	assert.Equal(t, SummaryKind, byName["legacy"].Kind)
	assert.Equal(t, "api", byName["duration"].Service)

	_, series, ok := s.MetricSeries("api", "requests")
	require.True(t, ok)
	require.Len(t, series, 1)
	assert.Equal(t, map[string]any{"route": "/users"}, series[0].Attributes)
	assert.Equal(t, 42.0, series[0].Points[0].Value)
	assert.Equal(t, t0.Add(-time.Minute), series[0].Points[0].StartTime)

	_, series, _ = s.MetricSeries("api", "duration")
	p := series[0].Points[0]
	assert.Equal(t, uint64(3), p.Count)
	assert.Equal(t, 12.5, *p.Sum)
	assert.Equal(t, []float64{5, 10}, p.Bounds)
	assert.Equal(t, []uint64{1, 2, 0}, p.Counts)

	_, series, _ = s.MetricSeries("api", "legacy")
	assert.Equal(t, []Quantile{{0.5, 2}}, series[0].Points[0].Quantiles)
	assert.Equal(t, 8.0, *series[0].Points[0].Sum)
}

func TestMetricSeriesSplitByAttributes(t *testing.T) {
	s := newTestStore(t)
	s.AppendMetrics(resourceMetrics("api", gauge("temp",
		protoNumber(t0, 1, "room", "a"),
		protoNumber(t0, 2, "room", "b"),
		protoNumber(t0.Add(time.Second), 3, "room", "a"),
	)))

	_, series, _ := s.MetricSeries("api", "temp")
	require.Len(t, series, 2)
	assert.Equal(t, "a", series[0].Attributes["room"])
	assert.Len(t, series[0].Points, 2)
	assert.Equal(t, "b", series[1].Attributes["room"])
	assert.Len(t, series[1].Points, 1)
	assert.Equal(t, 1, len(s.MetricList(time.Time{}, time.Time{})))
}

func TestStoredPointSize(t *testing.T) {
	// The buffer is allocated in full up front; main.go sizes it with this in mind.
	assert.Equal(t, uintptr(48), unsafe.Sizeof(storedPoint{}))
}

func TestMetricPointsAreOrderedAndDeduplicated(t *testing.T) {
	s := newMetricStore(10)
	for _, at := range []time.Duration{2, 0, 1, 3} {
		s.append("api", gauge("g", protoNumber(t0.Add(at*time.Second), float64(at))))
	}
	// A re-sent point with the same time: the last one received wins.
	s.append("api", gauge("g", protoNumber(t0.Add(3*time.Second), 30)))

	_, series, _ := s.series("api", "g")
	assert.Equal(t, []float64{0, 1, 2, 30}, pointValues(series[0]))
}

func TestFullBufferOverwritesOldestPoints(t *testing.T) {
	s := newMetricStore(3)
	s.append("api", gauge("a", protoNumber(t0, 1), protoNumber(t0.Add(time.Second), 2)))
	s.append("api", gauge("b", protoNumber(t0.Add(2*time.Second), 3)))

	// Overwrites a's first point: a keeps one.
	s.append("api", gauge("b", protoNumber(t0.Add(3*time.Second), 4)))
	_, series, _ := s.series("api", "a")
	assert.Equal(t, []float64{2}, pointValues(series[0]))

	// Overwrites a's last point: a disappears.
	s.append("api", gauge("b", protoNumber(t0.Add(4*time.Second), 5)))
	_, _, ok := s.series("api", "a")
	assert.False(t, ok, "a metric disappears with its last point")
	list := s.list(time.Time{}, time.Time{})
	require.Len(t, list, 1)
	assert.Equal(t, "b", list[0].Name)
	assert.Equal(t, t0.Add(2*time.Second), list[0].FirstPoint)

	_, series, _ = s.series("api", "b")
	assert.Equal(t, []float64{3, 4, 5}, pointValues(series[0]))
	assert.Equal(t, uint(3), s.points.Count(), "the buffer never grows")
}

func TestOverwrittenSeriesIsRemovedFromItsMetric(t *testing.T) {
	s := newMetricStore(2)
	s.append("api", gauge("g", protoNumber(t0, 1, "room", "a")))
	s.append("api", gauge("g", protoNumber(t0, 2, "room", "b"), protoNumber(t0.Add(time.Second), 3, "room", "b")))

	_, series, _ := s.series("api", "g")
	require.Len(t, series, 1)
	assert.Equal(t, "b", series[0].Attributes["room"])
	assert.Equal(t, 1, s.list(time.Time{}, time.Time{})[0].SeriesCount)
}

func pointValues(series MetricSeries) []float64 {
	var values []float64
	for _, p := range series.Points {
		values = append(values, p.Value)
	}
	return values
}

func TestMetricKindChangeResetsTheMetric(t *testing.T) {
	s := newMetricStore(4)
	s.append("api", gauge("m", protoNumber(t0, 1, "a", "1"), protoNumber(t0, 1, "a", "2")))
	s.append("api", &metricsv1pb.Metric{Name: "m", Data: &metricsv1pb.Metric_Sum{Sum: &metricsv1pb.Sum{
		IsMonotonic:            true,
		AggregationTemporality: metricsv1pb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE,
		DataPoints:             []*metricsv1pb.NumberDataPoint{protoNumber(t0.Add(time.Second), 5)},
	}}})

	descriptor, series, _ := s.series("api", "m")
	assert.Equal(t, CounterKind, descriptor.Kind)
	require.Len(t, series, 1, "the gauge's points no longer belong to the metric")
	assert.Equal(t, 5.0, series[0].Points[0].Value)

	// Overwriting the old gauge points must not remove the new counter.
	for i := 2; i <= 4; i++ {
		s.append("api", &metricsv1pb.Metric{Name: "m", Data: &metricsv1pb.Metric_Sum{Sum: &metricsv1pb.Sum{
			IsMonotonic:            true,
			AggregationTemporality: metricsv1pb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE,
			DataPoints:             []*metricsv1pb.NumberDataPoint{protoNumber(t0.Add(time.Duration(i)*time.Second), float64(5*i))},
		}}})
	}
	_, series, ok := s.series("api", "m")
	require.True(t, ok)
	assert.Equal(t, []float64{5, 10, 15, 20}, pointValues(series[0]))
}

func TestMetricPointsWithoutRecordedValueAreSkipped(t *testing.T) {
	s := newMetricStore(10)
	empty := protoNumber(t0, 0)
	empty.Flags = uint32(metricsv1pb.DataPointFlags_DATA_POINT_FLAGS_NO_RECORDED_VALUE_MASK)
	s.append("api", gauge("g", empty, protoNumber(t0.Add(time.Second), 7)))

	_, series, _ := s.series("api", "g")
	require.Len(t, series[0].Points, 1)
	assert.Equal(t, 7.0, series[0].Points[0].Value)
}

func TestMetricListTimeRange(t *testing.T) {
	s := newMetricStore(10)
	s.append("api", gauge("early", protoNumber(t0, 1)))
	s.append("api", gauge("late", protoNumber(t0.Add(time.Hour), 1)))

	names := func(from, to time.Time) []string {
		var result []string
		for _, m := range s.list(from, to) {
			result = append(result, m.Name)
		}
		return result
	}
	assert.Equal(t, []string{"early", "late"}, names(time.Time{}, time.Time{}))
	assert.Equal(t, []string{"late"}, names(t0.Add(time.Minute), time.Time{}))
	assert.Equal(t, []string{"early"}, names(time.Time{}, t0.Add(time.Minute)))
}

func TestExponentialBuckets(t *testing.T) {
	// Scale 0: base 2, bucket i holds (2^i, 2^(i+1)].
	bounds, counts := exponentialBuckets(&metricsv1pb.ExponentialHistogramDataPoint{
		Scale:     0,
		ZeroCount: 4,
		Positive:  &metricsv1pb.ExponentialHistogramDataPoint_Buckets{Offset: 0, BucketCounts: []uint64{1, 2}},
		Negative:  &metricsv1pb.ExponentialHistogramDataPoint_Buckets{Offset: 1, BucketCounts: []uint64{3}},
	})
	// [-4,-2): 3 · zero: 4 · (0,1]: gap · (1,2]: 1 · (2,4]: 2 · above 4: 0
	assert.Equal(t, []float64{-2, 0, 1, 2, 4}, bounds)
	assert.Equal(t, []uint64{3, 4, 0, 1, 2, 0}, counts)
	assert.True(t, validBuckets(bounds, counts))

	// Scale 1: base √2.
	bounds, _ = exponentialBuckets(&metricsv1pb.ExponentialHistogramDataPoint{
		Scale:    1,
		Positive: &metricsv1pb.ExponentialHistogramDataPoint_Buckets{Offset: 2, BucketCounts: []uint64{1}},
	})
	assert.InDeltaSlice(t, []float64{0, 2, 2.828427}, bounds, 1e-6)
}

func TestValidBuckets(t *testing.T) {
	assert.True(t, validBuckets([]float64{1, 2}, []uint64{0, 0, 0}))
	assert.False(t, validBuckets([]float64{1, 2}, []uint64{0, 0}), "one count too few")
	assert.False(t, validBuckets([]float64{2, 1}, []uint64{0, 0, 0}), "not increasing")
	assert.False(t, validBuckets(nil, nil), "no buckets")
}
