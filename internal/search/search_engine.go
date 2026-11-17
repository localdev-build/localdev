package search

import (
	"fmt"
	"slices"
	"strings"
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

// SearchLogsOptions filters the logs. Zero values don't filter.
type SearchLogsOptions struct {
	Levels   []models.LogLevel
	Services []string
	// TraceID keeps the logs written inside spans of this trace (lowercase hex).
	TraceID string
	// Query matches part of the message or of an attribute value (case-insensitive).
	Query string
	From  time.Time
	Until time.Time
	// Limit caps the number of logs returned (the newest ones).
	Limit int
}

// SearchLogs returns the matching logs, newest first, and how many matched before Limit.
func (e *Engine) SearchLogs(opts SearchLogsOptions) (logs []models.Logline, total int, err error) {
	logs = []models.Logline{}
	query := strings.ToLower(strings.TrimSpace(opts.Query))
	traceID := strings.ToLower(opts.TraceID)

	for l := range e.store.Logs() { // newest first
		line := mapToLogline(l)
		switch {
		case len(opts.Services) != 0 && !slices.Contains(opts.Services, line.Service),
			len(opts.Levels) != 0 && !slices.Contains(opts.Levels, line.Level),
			traceID != "" && line.TraceID != traceID,
			!opts.From.IsZero() && line.Timestamp.Before(opts.From),
			!opts.Until.IsZero() && line.Timestamp.After(opts.Until),
			query != "" && !logMatches(line, query):
			continue
		}
		total++
		if opts.Limit <= 0 || len(logs) < opts.Limit {
			logs = append(logs, line)
		}
	}
	return logs, total, nil
}

// logMatches reports whether the message or an attribute value contains query (lowercase).
func logMatches(line models.Logline, query string) bool {
	if strings.Contains(strings.ToLower(line.Message), query) {
		return true
	}
	for _, value := range line.Attributes {
		if strings.Contains(strings.ToLower(fmt.Sprint(value)), query) {
			return true
		}
	}
	return false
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
