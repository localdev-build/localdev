package search

import (
	"errors"
	"math"
	"slices"
	"time"

	"github.com/localdev-build/localdev/internal/store"
)

// ErrMetricNotFound is returned when a service never reported the requested metric.
var ErrMetricNotFound = errors.New("metric not found")

// ListMetricsOptions filters the metric list.
type ListMetricsOptions struct {
	// From and To keep only metrics with a point in the range; zero values are unbounded.
	From, To time.Time
}

// ListMetrics returns the metrics reported by all services, sorted by service and name.
func (e *Engine) ListMetrics(opts ListMetricsOptions) []store.MetricInfo {
	return e.store.MetricList(opts.From, opts.To)
}

// MetricDataOptions selects the series of one metric.
type MetricDataOptions struct {
	Service, Name string
	// From and To keep only points in the range; zero values are unbounded.
	From, To time.Time
}

// MetricData is a metric with its series, prepared for charting.
type MetricData struct {
	Metric store.MetricDescriptor
	Series []SeriesData
}

// SeriesData is one series of a metric: its attribute values and its points.
type SeriesData struct {
	Attributes map[string]any
	Points     []PointData
}

// PointData is a point prepared for charting. Which fields are set depends on the metric kind:
//
//   - gauge and up-down counter: Value.
//   - counter: Value is the total; Increase and Rate (per second) are since the previous point,
//     and unknown for the first point of a cumulative counter.
//   - histogram (explicit and exponential): the measurements recorded in the point's interval,
//     not since the service started: Count, Sum, Avg, P50/P95/P99 and the buckets. Min and Max
//     only when they were reported for exactly that interval.
//   - summary: Count, Sum, Avg and the reported Quantiles, since the service started.
//
// Optional values are nil when unknown or not finite.
type PointData struct {
	Time time.Time

	Value, Increase, Rate *float64

	Count              *uint64
	Sum, Avg, Min, Max *float64
	P50, P95, P99      *float64
	Bounds             []float64
	Counts             []uint64

	Quantiles []store.Quantile
}

// MetricData returns the series of a metric with their points in [From, To].
func (e *Engine) MetricData(opts MetricDataOptions) (MetricData, error) {
	descriptor, series, ok := e.store.MetricSeries(opts.Service, opts.Name)
	if !ok {
		return MetricData{}, ErrMetricNotFound
	}

	result := MetricData{Metric: descriptor, Series: make([]SeriesData, 0, len(series))}
	for _, s := range series {
		// Derive from all stored points, then trim: the point before From is the baseline of
		// the first rate in the range.
		points := slices.DeleteFunc(derivePoints(descriptor, s.Points), func(p PointData) bool {
			return (!opts.From.IsZero() && p.Time.Before(opts.From)) || (!opts.To.IsZero() && p.Time.After(opts.To))
		})
		if len(points) > 0 {
			result.Series = append(result.Series, SeriesData{Attributes: s.Attributes, Points: points})
		}
	}
	return result, nil
}

func derivePoints(metric store.MetricDescriptor, points []store.MetricPoint) []PointData {
	switch metric.Kind {
	case store.GaugeKind:
		return valuePoints(points, false)
	case store.UpDownCounterKind:
		return valuePoints(points, metric.Temporality == store.DeltaTemporality)
	case store.CounterKind:
		return counterPoints(points, metric.Temporality)
	case store.HistogramKind, store.ExponentialHistogramKind:
		return histogramPoints(points, metric.Temporality)
	case store.SummaryKind:
		return summaryPoints(points)
	default:
		return nil
	}
}

// valuePoints plots the values as they are; delta values are summed up into a running total.
func valuePoints(points []store.MetricPoint, delta bool) []PointData {
	result := make([]PointData, len(points))
	var total float64
	for i, p := range points {
		value := p.Value
		if delta {
			total += p.Value
			value = total
		}
		result[i] = PointData{Time: p.Time, Value: finite(value)}
	}
	return result
}

func counterPoints(points []store.MetricPoint, temporality store.Temporality) []PointData {
	result := make([]PointData, len(points))
	var total float64
	for i, p := range points {
		out := PointData{Time: p.Time}

		if temporality == store.DeltaTemporality {
			total += p.Value
			out.Value = finite(total)
			out.Increase = finite(p.Value)
			since := p.StartTime
			if since.IsZero() && i > 0 {
				since = points[i-1].Time
			}
			out.Rate = rate(p.Value, since, p.Time)
		} else {
			out.Value = finite(p.Value)
			if i > 0 {
				prev := points[i-1]
				increase, since := p.Value-prev.Value, prev.Time
				if restarted(prev, p) || increase < 0 {
					// The service restarted and the counter started again from zero.
					increase = p.Value
					if p.StartTime.After(prev.Time) {
						since = p.StartTime
					}
				}
				out.Increase = finite(increase)
				out.Rate = rate(increase, since, p.Time)
			}
		}

		result[i] = out
	}
	return result
}

func histogramPoints(points []store.MetricPoint, temporality store.Temporality) []PointData {
	result := make([]PointData, len(points))
	for i, p := range points {
		// A cumulative point covers everything since the service started; the difference from
		// the previous point is what was recorded in between. The first point, and the first
		// after a restart, already cover only their own interval.
		if temporality == store.CumulativeTemporality && i > 0 {
			if interval, ok := histogramDifference(points[i-1], p); ok {
				result[i] = distributionPoint(interval)
				continue
			}
		}
		result[i] = distributionPoint(p)
	}
	return result
}

// histogramDifference returns what a cumulative histogram recorded between prev and p, without
// Min and Max (they cover the whole history). ok is false if the histogram was reset in between.
func histogramDifference(prev, p store.MetricPoint) (store.MetricPoint, bool) {
	if restarted(prev, p) || p.Count < prev.Count {
		return store.MetricPoint{}, false
	}
	interval := store.MetricPoint{StartTime: prev.Time, Time: p.Time, Count: p.Count - prev.Count}
	if p.Sum != nil && prev.Sum != nil {
		sum := *p.Sum - *prev.Sum
		interval.Sum = &sum
	}
	if slices.Equal(p.Bounds, prev.Bounds) && len(p.Counts) == len(prev.Counts) && p.Counts != nil {
		counts := make([]uint64, len(p.Counts))
		for i := range counts {
			if p.Counts[i] < prev.Counts[i] {
				return store.MetricPoint{}, false
			}
			counts[i] = p.Counts[i] - prev.Counts[i]
		}
		interval.Bounds, interval.Counts = p.Bounds, counts
	}
	return interval, true
}

func distributionPoint(p store.MetricPoint) PointData {
	count := p.Count
	out := PointData{
		Time:   p.Time,
		Count:  &count,
		Min:    finitePtr(p.Min),
		Max:    finitePtr(p.Max),
		Bounds: p.Bounds,
		Counts: p.Counts,
	}
	if out.Sum = finitePtr(p.Sum); out.Sum != nil && count > 0 {
		out.Avg = finite(*out.Sum / float64(count))
	}
	if count > 0 && p.Counts != nil {
		out.P50 = bucketQuantile(0.50, p.Bounds, p.Counts, out.Min, out.Max)
		out.P95 = bucketQuantile(0.95, p.Bounds, p.Counts, out.Min, out.Max)
		out.P99 = bucketQuantile(0.99, p.Bounds, p.Counts, out.Min, out.Max)
	}
	return out
}

func summaryPoints(points []store.MetricPoint) []PointData {
	result := make([]PointData, len(points))
	for i, p := range points {
		out := distributionPoint(store.MetricPoint{Time: p.Time, Count: p.Count, Sum: p.Sum})
		for _, q := range p.Quantiles {
			if finite(q.Value) != nil {
				out.Quantiles = append(out.Quantiles, q)
			}
		}
		result[i] = out
	}
	return result
}

// HistogramQuantile estimates the q-quantile (0.95 for p95) of the observations in histogram
// buckets, as bucketQuantile does for each point; nil if it can't be estimated.
func HistogramQuantile(q float64, bounds []float64, counts []uint64, min, max *float64) *float64 {
	return bucketQuantile(q, bounds, counts, min, max)
}

// bucketQuantile estimates the q-quantile of the observations in histogram buckets, interpolating
// linearly within the bucket it falls in, like Prometheus' histogram_quantile. min and max, when
// known, bound the open-ended first and last buckets.
func bucketQuantile(q float64, bounds []float64, counts []uint64, min, max *float64) *float64 {
	var total uint64
	for _, c := range counts {
		total += c
	}
	if total == 0 {
		return nil
	}

	rank := q * float64(total)
	var below float64 // observations in the buckets before i
	for i, c := range counts {
		if c == 0 || below+float64(c) < rank {
			below += float64(c)
			continue
		}
		lower, upper, ok := bucketRange(i, bounds, min, max)
		if !ok {
			return nil
		}
		return finite(lower + (upper-lower)*(rank-below)/float64(c))
	}
	return nil
}

// bucketRange returns the range of values in bucket i. Without min, the first bucket is assumed
// to start at 0 if its bound is positive (as in Prometheus); without max, values in the last
// bucket are estimated at the highest bound.
func bucketRange(i int, bounds []float64, min, max *float64) (lower, upper float64, ok bool) {
	switch {
	case i > 0:
		lower = bounds[i-1]
	case min != nil:
		lower = *min
	case len(bounds) > 0 && bounds[0] > 0:
		lower = 0
	case len(bounds) > 0:
		lower = bounds[0]
	default:
		return 0, 0, false // a single bucket and no min: nothing to interpolate in
	}

	switch {
	case i < len(bounds):
		upper = bounds[i]
	case max != nil:
		upper = *max
	default:
		upper = lower
	}

	if min != nil {
		lower = math.Max(lower, *min)
	}
	if max != nil {
		upper = math.Min(upper, *max)
	}
	return lower, math.Max(lower, upper), true
}

// restarted reports whether a cumulative series started over between prev and p.
func restarted(prev, p store.MetricPoint) bool {
	return !p.StartTime.IsZero() && !prev.StartTime.IsZero() && !p.StartTime.Equal(prev.StartTime)
}

func rate(increase float64, since, until time.Time) *float64 {
	seconds := until.Sub(since).Seconds()
	if since.IsZero() || seconds <= 0 {
		return nil
	}
	return finite(increase / seconds)
}

// finite returns &v, or nil if v is NaN or infinite (JSON can't encode them).
func finite(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

func finitePtr(v *float64) *float64 {
	if v == nil {
		return nil
	}
	return finite(*v)
}
