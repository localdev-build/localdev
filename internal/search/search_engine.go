package search

import (
	"errors"
	"slices"
	"time"

	"github.com/localdev-build/localdev/internal/models"
	"github.com/localdev-build/localdev/internal/store"
)

// Engine provides the search functionality over the in-memory store.
type Engine struct {
	store *store.Store
}

// NewEngine handles the search queries from the frontend, parsing the query.
func NewEngine(store *store.Store) *Engine {
	return &Engine{store: store}
}

// SearchLogsOptions provides a convenient way of searching through the logs.
type SearchLogsOptions struct {
	Levels   []models.LogLevel
	Services []string
	From     time.Time
	Until    time.Time
}

// SearchLogs searches the logs with the provided options.
func (e *Engine) SearchLogs(opts SearchLogsOptions) ([]models.Logline, error) {
	logs := []models.Logline{}

	for l := range e.store.Logs() {
		if len(opts.Services) != 0 && !slices.Contains(opts.Services, l.Service) {
			continue
		}
		if !opts.From.IsZero() && l.Time.Before(opts.From) {
			continue
		}
		if !opts.Until.IsZero() && l.Time.After(opts.Until) {
			continue
		}
		logs = append(logs, mapToLogline(l))
	}
	return logs, nil
}

func mapToLogline(l models.Log) models.Logline {
	return models.Logline{
		ID:         l.ID,
		Timestamp:  l.Time,
		Level:      models.MapToLogLevel(l.SeverityLevel),
		Message:    l.Message,
		Service:    l.Service,
		Attributes: l.Attributes,
	}
}

type SearchMetricsOptions struct {
	Name     string
	Services []string
	From     time.Time
	To       time.Time
}

// SearchMetrics searches the metrics with the provided options.
func (e Engine) SearchMetrics(opts SearchMetricsOptions) ([]models.Metric, error) {
	metrics := []models.Metric{}
	for m := range e.store.Metrics() {
		if opts.Name != "" && opts.Name != m.Name {
			continue
		}
		if len(opts.Services) != 0 && !slices.Contains(opts.Services, m.Service) {
			continue
		}
		metrics = append(metrics, m)
	}
	return metrics, nil
}

type GetMetricDataOptions struct {
	Name    string
	Service string
	From    time.Time
	To      time.Time
}

// GetMetricData returns data points for a specific metric.
func (e Engine) GetMetricData(opts GetMetricDataOptions) (models.Metric, error) {
	return models.Metric{}, errors.New("not implemented")
}
