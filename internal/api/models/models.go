package models

import "time"

type Log struct {
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`
	Service   string `json:"service"`
	Message   string `json:"message"`
	// TraceID and SpanID link the log to the span it was written in.
	TraceID    string         `json:"trace_id,omitempty"`
	SpanID     string         `json:"span_id,omitempty"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

type ListLogsRequest struct{}

type ListLogsResponse struct {
	// Logs are newest first.
	Logs []Log `json:"logs"`
	// Total is how many logs matched; Logs holds at most the requested limit of them.
	Total int `json:"total"`
}

// TraceSummary is one entry of the trace list.
type TraceSummary struct {
	TraceID string `json:"traceId"`
	// RootName and RootService describe the root span. When it hasn't been received (yet),
	// RootMissing is set and they describe the earliest span instead.
	RootName    string    `json:"rootName"`
	RootService string    `json:"rootService"`
	RootMissing bool      `json:"rootMissing,omitempty"`
	Start       time.Time `json:"start"`
	DurationMs  float64   `json:"durationMs"`
	SpanCount   int       `json:"spanCount"`
	ErrorCount  int       `json:"errorCount"`
	Services    []string  `json:"services"`
	// Interruptions are service processes that stopped while the trace was incomplete, probably
	// cutting it short: what they hadn't finished, or hadn't sent yet, was lost.
	Interruptions []Interruption `json:"interruptions,omitempty"`
}

// Interruption is a service process that stopped on its own while a trace was in progress.
type Interruption struct {
	Service string    `json:"service"`
	At      time.Time `json:"at"`
	// Crashed is true for a non-zero exit status or a kill signal, false for a clean exit.
	Crashed bool   `json:"crashed"`
	Reason  string `json:"reason,omitempty"`
}

type ListTracesResponse struct {
	Traces []TraceSummary `json:"traces"`
	// Total is how many traces matched; Traces holds at most the requested limit of them.
	Total int `json:"total"`
}

type Span struct {
	TraceID      string `json:"traceId"`
	SpanID       string `json:"spanId"`
	ParentSpanID string `json:"parentSpanId,omitempty"`
	Name         string `json:"name"`
	// Kind is internal, server, client, producer, consumer or unspecified.
	Kind    string `json:"kind"`
	Service string `json:"service"`
	// Scope is the instrumentation library that created the span.
	Scope      string    `json:"scope,omitempty"`
	Start      time.Time `json:"start"`
	DurationMs float64   `json:"durationMs"`
	// Status is ok, error or unset.
	Status        string         `json:"status"`
	StatusMessage string         `json:"statusMessage,omitempty"`
	Attributes    map[string]any `json:"attributes"`
	Resource      map[string]any `json:"resource"`
	Events        []SpanEvent    `json:"events"`
}

type SpanEvent struct {
	Time       time.Time      `json:"time"`
	Name       string         `json:"name"`
	Attributes map[string]any `json:"attributes"`
}

type TraceResponse struct {
	TraceID string `json:"traceId"`
	// Spans are sorted by start time. A span whose parent isn't among them is an orphan: its
	// parent hasn't been received (yet).
	Spans []Span `json:"spans"`
	// Interruptions: see TraceSummary.
	Interruptions []Interruption `json:"interruptions,omitempty"`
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
