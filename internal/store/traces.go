package store

import (
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/localdev-build/localdev/internal/models"
	"github.com/rs/zerolog/log"

	tracesv1pb "go.opentelemetry.io/proto/otlp/trace/v1"
)

// SpanKind says what a span represents in a request's path.
type SpanKind int

const (
	UnspecifiedSpanKind SpanKind = iota
	InternalSpanKind
	ServerSpanKind
	ClientSpanKind
	ProducerSpanKind
	ConsumerSpanKind
)

func (k SpanKind) String() string {
	switch k {
	case InternalSpanKind:
		return "internal"
	case ServerSpanKind:
		return "server"
	case ClientSpanKind:
		return "client"
	case ProducerSpanKind:
		return "producer"
	case ConsumerSpanKind:
		return "consumer"
	default:
		return "unspecified"
	}
}

// SpanStatus is the outcome of a span, as set by the instrumentation.
type SpanStatus int

const (
	UnsetSpanStatus SpanStatus = iota
	OKSpanStatus
	ErrorSpanStatus
)

func (s SpanStatus) String() string {
	switch s {
	case OKSpanStatus:
		return "ok"
	case ErrorSpanStatus:
		return "error"
	default:
		return "unset"
	}
}

// Span is one operation of a trace.
type Span struct {
	// TraceID, SpanID and ParentSpanID are lowercase hex. ParentSpanID is empty for a root span.
	TraceID, SpanID, ParentSpanID string

	Name    string
	Kind    SpanKind
	Service string
	// Scope is the name of the instrumentation library that created the span.
	Scope      string
	Start, End time.Time

	Status        SpanStatus
	StatusMessage string

	Attributes map[string]any
	// Resource describes the process that reported the span; spans of one export share it.
	Resource map[string]any
	Events   []SpanEvent
}

// SpanEvent is something that happened during a span, like a logged exception.
type SpanEvent struct {
	Time       time.Time
	Name       string
	Attributes map[string]any
}

// TraceSummary describes a trace for the trace list.
type TraceSummary struct {
	TraceID string
	// Root is the root span (the one without a parent). If it hasn't been received (yet),
	// RootMissing is set and Root is the earliest span instead.
	Root        Span
	RootMissing bool
	// Start and End span all received spans.
	Start, End time.Time
	SpanCount  int
	ErrorCount int
	// Services are the services with spans in the trace, sorted.
	Services []string
}

// traceStore keeps spans in one ring buffer, allocated once, and indexes them by trace. When
// the buffer is full, each new span overwrites the oldest one, and the trace that span belonged
// to is evicted whole, so a trace is never shown with spans missing at random. Spans of an
// evicted trace that arrive later start a new, partial trace.
type traceStore struct {
	mu     sync.RWMutex
	traces map[string]*storedTrace
	spans  *RingBuffer[ringSpan]
}

type ringSpan struct {
	span  *Span
	trace *storedTrace
}

type storedTrace struct {
	id    string
	spans []*Span // in the order received
	gone  bool    // evicted; its spans left in the buffer no longer count

	// Kept up to date as spans arrive, so listing traces doesn't walk every span.
	start, end time.Time
	errors     int
	services   map[string]struct{}
	root       *Span // earliest span without a parent
	earliest   *Span // earliest span of any kind
}

func newTraceStore(capacity uint) *traceStore {
	return &traceStore{
		traces: map[string]*storedTrace{},
		spans:  NewRingBuffer[ringSpan](capacity),
	}
}

// append stores the spans of one export from the collector.
func (s *traceStore) append(resourceSpans []*tracesv1pb.ResourceSpans) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, rs := range resourceSpans {
		if rs.Resource == nil {
			log.Warn().Msg("dropping spans with no resource associated with them")
			continue
		}
		resource := models.RemapAttributes(rs.Resource.Attributes)
		service, _ := resource["service.name"].(string)
		if service == "" {
			service = "<unknown>"
		}

		for _, scopeSpans := range rs.ScopeSpans {
			scope := ""
			if scopeSpans.Scope != nil {
				scope = scopeSpans.Scope.Name
			}
			for _, protoSpan := range scopeSpans.Spans {
				span, ok := spanFromProto(protoSpan, service, scope, resource)
				if !ok {
					log.Debug().Msgf("dropping span %q of %s: invalid trace or span ID", protoSpan.Name, service)
					continue
				}
				s.add(span)
			}
		}
	}
}

func (s *traceStore) add(span *Span) {
	trace, ok := s.traces[span.TraceID]
	if !ok {
		trace = &storedTrace{id: span.TraceID, services: map[string]struct{}{}}
		s.traces[span.TraceID] = trace
	}
	trace.spans = append(trace.spans, span)
	if trace.start.IsZero() || span.Start.Before(trace.start) {
		trace.start = span.Start
	}
	if span.End.After(trace.end) {
		trace.end = span.End
	}
	if span.Status == ErrorSpanStatus {
		trace.errors++
	}
	trace.services[span.Service] = struct{}{}
	if trace.earliest == nil || span.Start.Before(trace.earliest.Start) {
		trace.earliest = span
	}
	if span.ParentSpanID == "" && (trace.root == nil || span.Start.Before(trace.root.Start)) {
		trace.root = span
	}

	if oldest, overwritten := s.spans.Append(ringSpan{span, trace}); overwritten && oldest.trace != nil {
		s.evict(oldest.trace)
	}
}

func (s *traceStore) evict(trace *storedTrace) {
	if trace.gone {
		return
	}
	trace.gone = true
	delete(s.traces, trace.id)
}

// summaries returns a summary of every stored trace, newest first.
func (s *traceStore) summaries() []TraceSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]TraceSummary, 0, len(s.traces))
	for _, trace := range s.traces {
		summary := TraceSummary{
			TraceID:    trace.id,
			Start:      trace.start,
			End:        trace.end,
			SpanCount:  len(trace.spans),
			ErrorCount: trace.errors,
			Services:   slices.Sorted(maps.Keys(trace.services)),
		}
		if trace.root != nil {
			summary.Root = *trace.root
		} else {
			summary.Root, summary.RootMissing = *trace.earliest, true
		}
		result = append(result, summary)
	}
	slices.SortFunc(result, func(a, b TraceSummary) int { return b.Start.Compare(a.Start) })
	return result
}

// trace returns the spans of a trace sorted by start time. ok is false for an unknown trace.
func (s *traceStore) trace(id string) (spans []Span, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	trace, ok := s.traces[id]
	if !ok {
		return nil, false
	}
	spans = make([]Span, len(trace.spans))
	for i, span := range trace.spans {
		spans[i] = *span
	}
	slices.SortStableFunc(spans, func(a, b Span) int { return a.Start.Compare(b.Start) })
	return spans, true
}

func spanFromProto(p *tracesv1pb.Span, service, scope string, resource map[string]any) (*Span, bool) {
	traceID, spanID := models.TraceID(p.TraceId), models.SpanID(p.SpanId)
	if traceID == "" || spanID == "" {
		return nil, false
	}
	span := &Span{
		TraceID:      traceID,
		SpanID:       spanID,
		ParentSpanID: models.SpanID(p.ParentSpanId),
		Name:         p.Name,
		Kind:         spanKindFromProto(p.Kind),
		Service:      service,
		Scope:        scope,
		Start:        unixNano(p.StartTimeUnixNano),
		End:          unixNano(p.EndTimeUnixNano),
		Attributes:   models.RemapAttributes(p.Attributes),
		Resource:     resource,
	}
	if p.Status != nil {
		span.StatusMessage = p.Status.Message
		switch p.Status.Code {
		case tracesv1pb.Status_STATUS_CODE_OK:
			span.Status = OKSpanStatus
		case tracesv1pb.Status_STATUS_CODE_ERROR:
			span.Status = ErrorSpanStatus
		}
	}
	for _, event := range p.Events {
		span.Events = append(span.Events, SpanEvent{
			Time:       unixNano(event.TimeUnixNano),
			Name:       event.Name,
			Attributes: models.RemapAttributes(event.Attributes),
		})
	}
	return span, true
}

func spanKindFromProto(kind tracesv1pb.Span_SpanKind) SpanKind {
	switch kind {
	case tracesv1pb.Span_SPAN_KIND_INTERNAL:
		return InternalSpanKind
	case tracesv1pb.Span_SPAN_KIND_SERVER:
		return ServerSpanKind
	case tracesv1pb.Span_SPAN_KIND_CLIENT:
		return ClientSpanKind
	case tracesv1pb.Span_SPAN_KIND_PRODUCER:
		return ProducerSpanKind
	case tracesv1pb.Span_SPAN_KIND_CONSUMER:
		return ConsumerSpanKind
	default:
		return UnspecifiedSpanKind
	}
}
