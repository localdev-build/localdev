package models

import "time"

type Log struct {
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`
	Service   string `json:"service"`
	Message   string `json:"message"`
}

type ListLogsRequest struct{}

type ListLogsResponse struct {
	Logs []Log `json:"logs"`
}

// MetricDescriptor identifies a metric of a service.
type MetricDescriptor struct {
	Service     string `json:"service"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Unit        string `json:"unit"`
	// Type is gauge, counter, updowncounter, histogram, exponential_histogram or summary.
	Type string `json:"type"`
	// Temporality is "delta" or "cumulative" for counters and histograms, empty otherwise.
	Temporality string `json:"temporality,omitempty"`
}

// MetricInfo is one entry of the metric list.
type MetricInfo struct {
	MetricDescriptor
	// AttributeKeys are the attribute keys used by any series of the metric.
	AttributeKeys []string  `json:"attributeKeys"`
	SeriesCount   int       `json:"seriesCount"`
	FirstPoint    time.Time `json:"firstPoint"`
	LastPoint     time.Time `json:"lastPoint"`
}

type ListMetricsResponse struct {
	Metrics []MetricInfo `json:"metrics"`
}

// MetricSeriesResponse is a metric with one series per set of attribute values.
type MetricSeriesResponse struct {
	Metric MetricDescriptor `json:"metric"`
	Series []MetricSeries   `json:"series"`
}

type MetricSeries struct {
	Attributes map[string]any `json:"attributes"`
	Points     []MetricPoint  `json:"points"`
}

// MetricPoint is a point prepared for charting; see search.PointData for which fields each
// metric type sets. Missing fields are unknown.
type MetricPoint struct {
	Time time.Time `json:"time"`

	Value    *float64 `json:"value,omitempty"`
	Increase *float64 `json:"increase,omitempty"`
	Rate     *float64 `json:"rate,omitempty"`

	Count *uint64  `json:"count,omitempty"`
	Sum   *float64 `json:"sum,omitempty"`
	Avg   *float64 `json:"avg,omitempty"`
	Min   *float64 `json:"min,omitempty"`
	Max   *float64 `json:"max,omitempty"`
	P50   *float64 `json:"p50,omitempty"`
	P95   *float64 `json:"p95,omitempty"`
	P99   *float64 `json:"p99,omitempty"`
	// Bounds and Counts are histogram buckets: counts[i] values fall in (bounds[i-1], bounds[i]],
	// and the last count is for values above the last bound.
	Bounds []float64 `json:"bounds,omitempty"`
	Counts []uint64  `json:"counts,omitempty"`

	Quantiles []Quantile `json:"quantiles,omitempty"`
}

type Quantile struct {
	Quantile float64 `json:"quantile"`
	Value    float64 `json:"value"`
}

type CollectorInfoResponse struct {
	Location  string            `json:"location"`
	Arguments []string          `json:"arguments"`
	Logfile   string            `json:"log_file"`
	Env       map[string]string `json:"env"`
	Status    string            `json:"status"`
}
