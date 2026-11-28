package search

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/localdev-build/localdev/internal/project"
	"github.com/localdev-build/localdev/internal/store"
)

// ErrTraceNotFound is returned for a trace that was never received, or has been evicted.
var ErrTraceNotFound = errors.New("trace not found")

// TraceStatusFilter keeps traces with or without errors.
type TraceStatusFilter int

const (
	AnyTraceStatus TraceStatusFilter = iota
	// ErrorTraces have at least one span with an error status.
	ErrorTraces
	// OKTraces are complete (their root span arrived) and have no span with an error status. A
	// trace without its root isn't known to be OK: the root may still be running, or its process
	// stopped before reporting it.
	OKTraces
)

func (f TraceStatusFilter) String() string {
	switch f {
	case ErrorTraces:
		return "error"
	case OKTraces:
		return "ok"
	default:
		return ""
	}
}

// ListTracesOptions filters the trace list. Zero values don't filter.
type ListTracesOptions struct {
	// From and To keep traces that overlap the range: a long trace that started before From but
	// ended in the range (a 20-minute job that just failed) is kept.
	From, To time.Time
	// Services keeps traces with a span from any of these services.
	Services []string
	Status   TraceStatusFilter
	// MinDuration keeps traces that took at least this long.
	MinDuration time.Duration
	// Query matches the start of the trace ID, or part of the root operation or a service name
	// (case-insensitive).
	Query string
	// Limit caps the number of traces returned (the newest ones).
	Limit int
	// Exits are the service processes that stopped while ldev ran; traces they probably cut
	// short are marked interrupted (see Interruptions) and count as failed.
	Exits []ProcessExit
}

// ProcessExit is a service process that stopped on its own while ldev was running.
type ProcessExit struct {
	Service string
	At      time.Time
	// Crashed is true for a non-zero exit status or a kill signal, false for a clean exit.
	Crashed bool
	// Reason is how it ended, e.g. "exit status 3" or "signal: killed".
	Reason string
}

// ProcessExits lists the service processes that have ended while ldev runs: a crash (non-zero
// exit, a signal), a clean exit or a restart. current are the services' statuses now; past are
// the earlier runs of restarted services, by service name.
func ProcessExits(current map[string]project.BinaryStatus, past map[string][]project.BinaryStatus) []ProcessExit {
	var exits []ProcessExit
	add := func(service string, status project.BinaryStatus) {
		if status.StoppedAt.IsZero() || (status.State != project.CrashedState && status.State != project.StoppedState) {
			return
		}
		exit := ProcessExit{Service: service, At: status.StoppedAt, Crashed: status.State == project.CrashedState, Reason: "exited"}
		if status.Err != nil {
			exit.Reason = status.Err.Error()
		}
		exits = append(exits, exit)
	}
	for service, runs := range past {
		for _, status := range runs {
			add(service, status)
		}
	}
	for service, status := range current {
		add(service, status)
	}
	return exits
}

// TraceEntry is a trace in the list, with the process exits that probably interrupted it.
type TraceEntry struct {
	store.TraceSummary
	Interruptions []ProcessExit
}

// Failed reports whether a span failed, or the trace was cut short by a process exit.
func (t TraceEntry) Failed() bool {
	return t.ErrorCount > 0 || len(t.Interruptions) > 0
}

// interruptionWindow bounds how long after a trace's last received span a process exit is still
// blamed for it. Exporters send finished spans in batches every few seconds, so the spans
// finished just before a crash are lost with it: the last span that did arrive can end well
// before the crash.
const interruptionWindow = 5 * time.Minute

// Interruptions returns the exits that probably cut the trace short: the trace is incomplete
// (its root span never arrived, and won't if its process died), the exited service took part in
// it, and the exit happened after the trace started and within interruptionWindow of its last
// span. Spans a process hadn't finished, or hadn't sent yet, are lost when it stops.
func Interruptions(trace store.TraceSummary, exits []ProcessExit) []ProcessExit {
	if !trace.RootMissing {
		return nil
	}
	var result []ProcessExit
	for _, exit := range exits {
		if slices.Contains(trace.Services, exit.Service) &&
			!exit.At.Before(trace.Start) && exit.At.Before(trace.End.Add(interruptionWindow)) {
			result = append(result, exit)
		}
	}
	return result
}

// ListTraces returns the matching traces, newest first, and how many matched before Limit.
func (e *Engine) ListTraces(opts ListTracesOptions) (traces []TraceEntry, total int) {
	query := strings.ToLower(strings.TrimSpace(opts.Query))
	for _, summary := range e.store.TraceSummaries() {
		trace := TraceEntry{TraceSummary: summary, Interruptions: Interruptions(summary, opts.Exits)}
		if !matchesTrace(trace, opts, query) {
			continue
		}
		total++
		if opts.Limit <= 0 || len(traces) < opts.Limit {
			traces = append(traces, trace)
		}
	}
	return traces, total
}

func matchesTrace(trace TraceEntry, opts ListTracesOptions, query string) bool {
	switch {
	case !opts.From.IsZero() && trace.End.Before(opts.From),
		!opts.To.IsZero() && trace.Start.After(opts.To),
		opts.Status == ErrorTraces && !trace.Failed(),
		opts.Status == OKTraces && (trace.Failed() || trace.RootMissing),
		opts.MinDuration > 0 && trace.End.Sub(trace.Start) < opts.MinDuration:
		return false
	}
	if len(opts.Services) > 0 && !slices.ContainsFunc(trace.Services, func(s string) bool {
		return slices.Contains(opts.Services, s)
	}) {
		return false
	}
	if query == "" {
		return true
	}
	return strings.HasPrefix(trace.TraceID, query) ||
		strings.Contains(strings.ToLower(trace.Root.Name), query) ||
		slices.ContainsFunc(trace.Services, func(s string) bool { return strings.Contains(strings.ToLower(s), query) })
}

// Trace returns the spans of a trace, sorted by start time, and the exits that probably
// interrupted it.
func (e *Engine) Trace(traceID string, exits []ProcessExit) ([]store.Span, []ProcessExit, error) {
	spans, ok := e.store.Trace(strings.ToLower(traceID))
	if !ok {
		return nil, nil, ErrTraceNotFound
	}
	return spans, Interruptions(summarize(spans), exits), nil
}

// summarize is what Interruptions needs to know about a trace, from its spans.
func summarize(spans []store.Span) store.TraceSummary {
	summary := store.TraceSummary{RootMissing: true}
	services := map[string]struct{}{}
	for _, span := range spans {
		if summary.Start.IsZero() || span.Start.Before(summary.Start) {
			summary.Start = span.Start
		}
		if span.End.After(summary.End) {
			summary.End = span.End
		}
		if span.ParentSpanID == "" {
			summary.RootMissing = false
		}
		services[span.Service] = struct{}{}
	}
	summary.Services = slices.Sorted(maps.Keys(services))
	return summary
}
