package store

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/localdev-build/localdev/internal/models"
	"github.com/rs/zerolog/log"

	commonv1pb "go.opentelemetry.io/proto/otlp/common/v1"
	metricsv1pb "go.opentelemetry.io/proto/otlp/metrics/v1"
)

// MetricKind is the kind of instrument a metric comes from.
type MetricKind int

const (
	InvalidMetricKind MetricKind = iota
	// GaugeKind is a value sampled at a point in time (temperature, queue length).
	GaugeKind
	// CounterKind is a monotonic sum: it only goes up (requests served, bytes sent).
	CounterKind
	// UpDownCounterKind is a non-monotonic sum (active connections, items in a cache).
	UpDownCounterKind
	// HistogramKind is a distribution of measurements in explicit buckets (request duration).
	HistogramKind
	// ExponentialHistogramKind is a distribution in exponentially sized buckets. Its points are
	// converted to explicit buckets when stored.
	ExponentialHistogramKind
	// SummaryKind is a distribution reported as precomputed quantiles (legacy, Prometheus-style).
	SummaryKind
)

func (k MetricKind) String() string {
	switch k {
	case GaugeKind:
		return "gauge"
	case CounterKind:
		return "counter"
	case UpDownCounterKind:
		return "updowncounter"
	case HistogramKind:
		return "histogram"
	case ExponentialHistogramKind:
		return "exponential_histogram"
	case SummaryKind:
		return "summary"
	default:
		return "invalid"
	}
}

// Temporality says what the values of sums and histograms cover.
type Temporality int

const (
	// UnspecifiedTemporality applies to gauges and summaries.
	UnspecifiedTemporality Temporality = iota
	// DeltaTemporality: each point covers only the interval since the previous point.
	DeltaTemporality
	// CumulativeTemporality: each point covers everything since StartTime (usually process start).
	CumulativeTemporality
)

func (t Temporality) String() string {
	switch t {
	case DeltaTemporality:
		return "delta"
	case CumulativeTemporality:
		return "cumulative"
	default:
		return ""
	}
}

// MetricDescriptor identifies a metric of a service and describes its values.
type MetricDescriptor struct {
	Service     string
	Name        string
	Description string
	Unit        string
	Kind        MetricKind
	Temporality Temporality
}

// MetricPoint is one data point of a series, normalized across all metric kinds.
type MetricPoint struct {
	// StartTime is where a cumulative or delta point's interval begins; zero if not reported.
	StartTime, Time time.Time

	// Value is the value of a gauge, counter or up-down counter.
	Value float64

	// Count, Sum, Min and Max describe a histogram or summary. Sum, Min and Max are optional.
	Count         uint64
	Sum, Min, Max *float64

	// Bounds and Counts are the buckets of a histogram: Counts[i] observations fall in
	// (Bounds[i-1], Bounds[i]], and the last count is for values above the last bound, so
	// len(Counts) == len(Bounds)+1. Both are nil if the point has no buckets.
	Bounds []float64
	Counts []uint64

	// Quantiles are the precomputed quantiles of a summary.
	Quantiles []Quantile
}

// Quantile is one quantile of a summary, e.g. {0.99, 120} for p99 = 120.
type Quantile struct {
	Quantile, Value float64
}

// MetricSeries is one time series: a metric with one set of attribute values.
type MetricSeries struct {
	Attributes map[string]any
	// Points are in ascending time order.
	Points []MetricPoint
}

// MetricInfo is the summary of a metric shown in the metric list.
type MetricInfo struct {
	MetricDescriptor
	// AttributeKeys are the attribute keys used by any of the metric's series, sorted.
	AttributeKeys []string
	SeriesCount   int
	// FirstPoint and LastPoint are the times of the oldest and newest stored points.
	FirstPoint, LastPoint time.Time
}

// metricStore keeps the points of all metrics in one ring buffer, allocated once. When it is
// full, each new point overwrites the oldest one, whichever series it belongs to; a series (and a
// metric) disappears with its last point. Memory therefore never grows past the buffer, however
// many series the services report.
type metricStore struct {
	mu      sync.RWMutex
	metrics map[metricKey]*storedMetric
	points  *RingBuffer[storedPoint]
}

type metricKey struct{ service, name string }

type storedMetric struct {
	key        metricKey
	descriptor MetricDescriptor
	series     map[string]*storedSeries // by attributesKey
	// gone is set once the metric is no longer in metricStore.metrics (its last point was
	// overwritten, or the instrument changed), so its points left in the buffer are skipped.
	gone bool
}

type storedSeries struct {
	metric     *storedMetric
	key        string
	attributes map[string]any
	// points is how many of the buffer's points belong to the series.
	points int
}

// storedPoint is a MetricPoint packed into 48 bytes, so that the buffer is small enough to
// allocate in full up front.
type storedPoint struct {
	series *storedSeries // nil for a slot that was never written

	start, time int64 // Unix nanoseconds; 0 if not set
	value       float64
	count       uint64
	// distribution holds the rest of a histogram or summary point; nil for other kinds.
	distribution *distribution
}

type distribution struct {
	sum, min, max *float64
	bounds        []float64
	counts        []uint64
	quantiles     []Quantile
}

func newMetricStore(capacity uint) *metricStore {
	return &metricStore{
		metrics: map[metricKey]*storedMetric{},
		points:  NewRingBuffer[storedPoint](capacity),
	}
}

// append stores the data points of one metric reported by service.
func (s *metricStore) append(service string, m *metricsv1pb.Metric) {
	descriptor := MetricDescriptor{Service: service, Name: m.Name, Description: m.Description, Unit: m.Unit}
	points := protoMetricPoints(m, &descriptor)
	if descriptor.Kind == InvalidMetricKind {
		log.Debug().Msgf("dropping metric %s of %s: no data", m.Name, service)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	key := metricKey{service, m.Name}
	metric, ok := s.metrics[key]
	if !ok || metric.descriptor.Kind != descriptor.Kind || metric.descriptor.Temporality != descriptor.Temporality {
		// New, or the instrument changed (e.g. the service was rewritten and restarted): old
		// points can't be compared with new ones. The old points stay in the buffer until they
		// are overwritten, but no longer belong to the metric.
		if ok {
			metric.gone = true
		}
		metric = &storedMetric{key: key, series: map[string]*storedSeries{}}
		s.metrics[key] = metric
	}
	metric.descriptor = descriptor // description and unit may change

	for _, p := range points {
		series := metric.seriesFor(p.attributes)
		series.points++
		if oldest, overwritten := s.points.Append(pack(series, p.point)); overwritten && oldest.series != nil {
			s.release(oldest.series)
		}
	}
}

// seriesFor returns the series with the given attributes, creating it if needed.
func (metric *storedMetric) seriesFor(attributes map[string]any) *storedSeries {
	key := attributesKey(attributes)
	series, ok := metric.series[key]
	if !ok {
		series = &storedSeries{metric: metric, key: key, attributes: attributes}
		metric.series[key] = series
	}
	return series
}

// release accounts for an overwritten point of series, removing the series once its last point
// is gone, and the metric once its last series is.
func (s *metricStore) release(series *storedSeries) {
	series.points--
	if series.points > 0 {
		return
	}
	metric := series.metric
	delete(metric.series, series.key)
	if len(metric.series) == 0 && !metric.gone {
		metric.gone = true
		delete(s.metrics, metric.key)
	}
}

// current reports whether p belongs to a metric that is still stored.
func (p storedPoint) current() bool {
	return p.series != nil && !p.series.metric.gone
}

// list returns every metric with a point in [from, to]. A zero from or to is unbounded.
func (s *metricStore) list(from, to time.Time) []MetricInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()

	infos := make(map[*storedMetric]*MetricInfo, len(s.metrics))
	for p := range s.points.Scan(AscendingOrder) {
		if !p.current() {
			continue
		}
		metric := p.series.metric
		info, ok := infos[metric]
		if !ok {
			info = &MetricInfo{MetricDescriptor: metric.descriptor, SeriesCount: len(metric.series)}
			infos[metric] = info
		}
		t := unixNano(p.time)
		if info.FirstPoint.IsZero() || t.Before(info.FirstPoint) {
			info.FirstPoint = t
		}
		if t.After(info.LastPoint) {
			info.LastPoint = t
		}
	}

	result := make([]MetricInfo, 0, len(infos))
	for metric, info := range infos {
		if (!from.IsZero() && info.LastPoint.Before(from)) || (!to.IsZero() && info.FirstPoint.After(to)) {
			continue
		}
		keys := map[string]struct{}{}
		for _, series := range metric.series {
			for key := range series.attributes {
				keys[key] = struct{}{}
			}
		}
		info.AttributeKeys = slices.AppendSeq(make([]string, 0, len(keys)), maps.Keys(keys))
		slices.Sort(info.AttributeKeys)
		result = append(result, *info)
	}
	slices.SortFunc(result, func(a, b MetricInfo) int {
		return cmpStrings(a.Service, b.Service, a.Name, b.Name)
	})
	return result
}

// series returns every series of a metric, sorted by attributes, with points in time order. Of
// points with the same time (a re-sent export), the last one received is kept. ok is false if
// the service never reported the metric.
func (s *metricStore) series(service, name string) (descriptor MetricDescriptor, series []MetricSeries, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	metric, ok := s.metrics[metricKey{service, name}]
	if !ok {
		return MetricDescriptor{}, nil, false
	}

	pointsBySeries := make(map[*storedSeries][]MetricPoint, len(metric.series))
	for p := range s.points.Scan(AscendingOrder) { // in the order received
		if p.series != nil && p.series.metric == metric {
			pointsBySeries[p.series] = append(pointsBySeries[p.series], p.unpack())
		}
	}

	keys := slices.Sorted(maps.Keys(metric.series))
	series = make([]MetricSeries, 0, len(keys))
	for _, key := range keys {
		stored := metric.series[key]
		points := pointsBySeries[stored]
		// Exports normally arrive in order; a stable sort keeps the latest of equal times last.
		slices.SortStableFunc(points, func(a, b MetricPoint) int { return a.Time.Compare(b.Time) })
		points = keepLastOfEqualTimes(points)
		series = append(series, MetricSeries{Attributes: stored.attributes, Points: points})
	}
	return metric.descriptor, series, true
}

// keepLastOfEqualTimes drops all but the last of points with the same time. points is sorted by
// time; it is filtered in place.
func keepLastOfEqualTimes(points []MetricPoint) []MetricPoint {
	result := points[:0]
	for i, p := range points {
		if i+1 < len(points) && points[i+1].Time.Equal(p.Time) {
			continue
		}
		result = append(result, p)
	}
	return result
}

func pack(series *storedSeries, p MetricPoint) storedPoint {
	packed := storedPoint{series: series, start: nanos(p.StartTime), time: nanos(p.Time), value: p.Value, count: p.Count}
	if p.Sum != nil || p.Min != nil || p.Max != nil || p.Counts != nil || p.Quantiles != nil {
		packed.distribution = &distribution{
			sum: p.Sum, min: p.Min, max: p.Max, bounds: p.Bounds, counts: p.Counts, quantiles: p.Quantiles,
		}
	}
	return packed
}

func (p storedPoint) unpack() MetricPoint {
	point := MetricPoint{StartTime: unixNano(p.start), Time: unixNano(p.time), Value: p.value, Count: p.count}
	if d := p.distribution; d != nil {
		point.Sum, point.Min, point.Max = d.sum, d.min, d.max
		point.Bounds, point.Counts, point.Quantiles = d.bounds, d.counts, d.quantiles
	}
	return point
}

// nanos is the inverse of unixNano: the zero time becomes 0.
func nanos(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano()
}

func cmpStrings(a1, b1, a2, b2 string) int {
	if c := strings.Compare(a1, b1); c != 0 {
		return c
	}
	return strings.Compare(a2, b2)
}

// attributesKey is a canonical string for a set of attributes, used to tell series apart.
func attributesKey(attributes map[string]any) string {
	var b strings.Builder
	for _, key := range slices.Sorted(maps.Keys(attributes)) {
		fmt.Fprintf(&b, "%q=%#v;", key, attributes[key])
	}
	return b.String()
}

type attributedPoint struct {
	attributes map[string]any
	point      MetricPoint
}

// protoMetricPoints converts the data points of m and fills in the kind and temporality of
// descriptor. Points flagged as having no recorded value are skipped.
func protoMetricPoints(m *metricsv1pb.Metric, descriptor *MetricDescriptor) []attributedPoint {
	var points []attributedPoint
	add := func(attributes []*commonv1pb.KeyValue, flags uint32, p MetricPoint) {
		if flags&uint32(metricsv1pb.DataPointFlags_DATA_POINT_FLAGS_NO_RECORDED_VALUE_MASK) != 0 {
			return
		}
		points = append(points, attributedPoint{models.RemapAttributes(attributes), p})
	}

	switch data := m.Data.(type) {
	case *metricsv1pb.Metric_Gauge:
		descriptor.Kind = GaugeKind
		for _, dp := range data.Gauge.DataPoints {
			add(dp.Attributes, dp.Flags, numberPoint(dp))
		}
	case *metricsv1pb.Metric_Sum:
		descriptor.Kind = UpDownCounterKind
		if data.Sum.IsMonotonic {
			descriptor.Kind = CounterKind
		}
		descriptor.Temporality = protoTemporality(data.Sum.AggregationTemporality)
		for _, dp := range data.Sum.DataPoints {
			add(dp.Attributes, dp.Flags, numberPoint(dp))
		}
	case *metricsv1pb.Metric_Histogram:
		descriptor.Kind = HistogramKind
		descriptor.Temporality = protoTemporality(data.Histogram.AggregationTemporality)
		for _, dp := range data.Histogram.DataPoints {
			p := MetricPoint{
				StartTime: unixNano(dp.StartTimeUnixNano),
				Time:      unixNano(dp.TimeUnixNano),
				Count:     dp.Count,
				Sum:       dp.Sum,
				Min:       dp.Min,
				Max:       dp.Max,
			}
			if validBuckets(dp.ExplicitBounds, dp.BucketCounts) {
				p.Bounds, p.Counts = dp.ExplicitBounds, dp.BucketCounts
			}
			add(dp.Attributes, dp.Flags, p)
		}
	case *metricsv1pb.Metric_ExponentialHistogram:
		descriptor.Kind = ExponentialHistogramKind
		descriptor.Temporality = protoTemporality(data.ExponentialHistogram.AggregationTemporality)
		for _, dp := range data.ExponentialHistogram.DataPoints {
			p := MetricPoint{
				StartTime: unixNano(dp.StartTimeUnixNano),
				Time:      unixNano(dp.TimeUnixNano),
				Count:     dp.Count,
				Sum:       dp.Sum,
				Min:       dp.Min,
				Max:       dp.Max,
			}
			if bounds, counts := exponentialBuckets(dp); validBuckets(bounds, counts) {
				p.Bounds, p.Counts = bounds, counts
			}
			add(dp.Attributes, dp.Flags, p)
		}
	case *metricsv1pb.Metric_Summary:
		descriptor.Kind = SummaryKind
		for _, dp := range data.Summary.DataPoints {
			sum := dp.Sum
			p := MetricPoint{
				StartTime: unixNano(dp.StartTimeUnixNano),
				Time:      unixNano(dp.TimeUnixNano),
				Count:     dp.Count,
				Sum:       &sum,
			}
			for _, q := range dp.QuantileValues {
				p.Quantiles = append(p.Quantiles, Quantile{Quantile: q.Quantile, Value: q.Value})
			}
			add(dp.Attributes, dp.Flags, p)
		}
	}
	return points
}

func numberPoint(dp *metricsv1pb.NumberDataPoint) MetricPoint {
	p := MetricPoint{StartTime: unixNano(dp.StartTimeUnixNano), Time: unixNano(dp.TimeUnixNano)}
	switch v := dp.Value.(type) {
	case *metricsv1pb.NumberDataPoint_AsDouble:
		p.Value = v.AsDouble
	case *metricsv1pb.NumberDataPoint_AsInt:
		p.Value = float64(v.AsInt)
	}
	return p
}

func protoTemporality(t metricsv1pb.AggregationTemporality) Temporality {
	switch t {
	case metricsv1pb.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA:
		return DeltaTemporality
	case metricsv1pb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE:
		return CumulativeTemporality
	default:
		return UnspecifiedTemporality
	}
}

// unixNano converts a timestamp in Unix nanoseconds; 0 ("not set") becomes the zero time.
func unixNano[N int64 | uint64](ns N) time.Time {
	if ns == 0 {
		return time.Time{}
	}
	return time.Unix(0, int64(ns)).UTC()
}

// validBuckets reports whether bounds and counts form usable buckets: one more count than bounds,
// and finite, strictly increasing bounds.
func validBuckets(bounds []float64, counts []uint64) bool {
	if len(counts) == 0 || len(counts) != len(bounds)+1 {
		return false
	}
	for i, b := range bounds {
		if math.IsNaN(b) || math.IsInf(b, 0) || (i > 0 && b <= bounds[i-1]) {
			return false
		}
	}
	return true
}

// exponentialBuckets converts the buckets of an exponential histogram point to explicit bounds.
// With base = 2^(2^-scale), positive bucket i holds values in (base^i, base^(i+1)], negative
// bucket i holds values in [-base^(i+1), -base^i), and the zero bucket holds values within
// ZeroThreshold of zero.
func exponentialBuckets(dp *metricsv1pb.ExponentialHistogramDataPoint) (bounds []float64, counts []uint64) {
	boundary := func(index int32) float64 {
		return math.Exp2(float64(index) * math.Exp2(-float64(dp.Scale)))
	}

	// Negative buckets, from the most negative values up. The lower bound of the most negative
	// bucket is dropped: the first explicit bucket is unbounded below.
	if negative := dp.Negative; negative != nil {
		for i := len(negative.BucketCounts) - 1; i >= 0; i-- {
			counts = append(counts, negative.BucketCounts[i])
			bounds = append(bounds, -boundary(negative.Offset+int32(i)))
		}
	}

	// The zero bucket.
	counts = append(counts, dp.ZeroCount)
	bounds = append(bounds, dp.ZeroThreshold)

	if positive := dp.Positive; positive != nil {
		for i, count := range positive.BucketCounts {
			lower := boundary(positive.Offset + int32(i))
			upper := boundary(positive.Offset + int32(i) + 1)
			if lower > bounds[len(bounds)-1] {
				// A gap between the previous bound and this bucket; it holds no values.
				counts = append(counts, 0)
				bounds = append(bounds, lower)
			}
			counts = append(counts, count)
			bounds = append(bounds, upper)
		}
	}

	// Nothing lies above the last positive bucket.
	counts = append(counts, 0)
	return bounds, counts
}
