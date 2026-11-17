package search

import (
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
		TraceID:    l.TraceID,
		SpanID:     l.SpanID,
		Attributes: l.Attributes,
	}
}
