package store

import (
	"errors"
	"fmt"
	"iter"
	"math/rand"
	"sync"
	"time"

	"github.com/localdev-build/localdev/internal/models"
	"github.com/rs/zerolog/log"

	colsv1pb "go.opentelemetry.io/proto/otlp/logs/v1"
	metricsv1pb "go.opentelemetry.io/proto/otlp/metrics/v1"
	tracesv1pb "go.opentelemetry.io/proto/otlp/trace/v1"
)

// Store is an in-memory "database" which keeps the track of all the data. It has a predefined size for
// logs, metrics, and traces.
type Store struct {
	mu        sync.RWMutex
	resources map[string]resourceInfo

	metrics *metricStore
	traces  *traceStore
	logs    *RingBuffer[models.Log]
}

type resourceInfo struct {
	ServiceName       string
	MetricsLastUpdate time.Time
	LogsLastUpdate    time.Time
	TracesLastUpdate  time.Time
}

type resourceType int

const (
	logResource resourceType = iota
	metricResource
	traceResource
)

type LogCount = uint

// MetricPointCount is how many metric data points are kept, across all series. Each takes 48
// bytes in a buffer allocated once (histogram buckets are stored separately).
type MetricPointCount = uint

// TraceSpanCount is how many spans are kept, across all traces. When it is reached, the trace
// with the oldest span is dropped whole.
type TraceSpanCount = uint

// New returns a new instance of a Store.
func New(logsSize LogCount, metricPoints MetricPointCount, traceSpans TraceSpanCount) (*Store, error) {
	if logsSize == 0 {
		return nil, errors.New("invalid size of the logs buffer")
	}
	if metricPoints == 0 {
		return nil, errors.New("invalid size of the metrics buffer")
	}
	if traceSpans == 0 {
		return nil, errors.New("invalid size of the trace buffer")
	}

	return &Store{
		resources: map[string]resourceInfo{},
		metrics:   newMetricStore(metricPoints),
		traces:    newTraceStore(traceSpans),
		logs:      NewRingBuffer[models.Log](logsSize),
	}, nil
}

// AppendLogs appends the logs into the underlying store.
func (s *Store) AppendLogs(logs []*colsv1pb.ResourceLogs) {
	for idx := range logs {
		if logs[idx].Resource == nil {
			log.Warn().Msg("dropping logs with no resource associated with them")
			continue
		}

		resource := logs[idx].Resource
		resourceAttributes := resource.Attributes
		logAttributes := map[string]any{}
		serviceName := "<unknown>"
		for attributeIdx := range resourceAttributes {
			key := resourceAttributes[attributeIdx].Key
			value := resourceAttributes[attributeIdx].Value
			if key == "service.name" && value != nil {
				serviceName = value.GetStringValue()
			}
			logAttributes[key] = models.UnwrapProtoValue(value)
		}

		log.Debug().Msgf("attributes: %+v", logAttributes)

		if logs[idx].ScopeLogs != nil {
			scopedLogs := logs[idx].ScopeLogs

			for _, logline := range scopedLogs {
				for idx := range logline.LogRecords {
					randID := rand.Int63()

					l := models.MapToLog(logline.LogRecords[idx])
					l.ID = fmt.Sprintf("%d", randID)
					l.Service = serviceName
					log.Debug().Msgf("log (span: %s, trace:%s): %s %s", l.SpanID, l.TraceID,
						l.SeverityLevel, l.Message)

					s.logs.Append(l)
				}
			}
		}

		s.updateResourceInformation(serviceName, logResource)
	}
}

func (s *Store) updateResourceInformation(service string, rt resourceType) {
	s.mu.Lock()
	defer s.mu.Unlock()

	info, ok := s.resources[service]
	if !ok {
		info = resourceInfo{ServiceName: service}
	}
	switch rt {
	case logResource:
		info.LogsLastUpdate = time.Now().UTC()
	case metricResource:
		info.MetricsLastUpdate = time.Now().UTC()
	case traceResource:
		info.TracesLastUpdate = time.Now().UTC()
	default:
		panic("internal error: invalid resource type")
	}
	s.resources[service] = info
}

// AppendMetrics stores the data points of the metrics, by service.
func (s *Store) AppendMetrics(metrics []*metricsv1pb.ResourceMetrics) {
	for _, resourceMetrics := range metrics {
		if resourceMetrics.Resource == nil {
			log.Warn().Msg("dropping metrics with no resource associated with them")
			continue
		}

		serviceName := "<unknown>"
		for _, attribute := range resourceMetrics.Resource.Attributes {
			if attribute.Key == "service.name" && attribute.Value != nil {
				serviceName = attribute.Value.GetStringValue()
			}
		}

		for _, scopeMetrics := range resourceMetrics.ScopeMetrics {
			for _, metric := range scopeMetrics.Metrics {
				s.metrics.append(serviceName, metric)
			}
		}
		s.updateResourceInformation(serviceName, metricResource)
	}
}

// AppendTraces stores the spans of an export, indexed by trace.
func (s *Store) AppendTraces(traces []*tracesv1pb.ResourceSpans) {
	s.traces.append(traces)
	for _, rs := range traces {
		if rs.Resource == nil {
			continue
		}
		for _, attribute := range rs.Resource.Attributes {
			if attribute.Key == "service.name" && attribute.Value != nil {
				s.updateResourceInformation(attribute.Value.GetStringValue(), traceResource)
			}
		}
	}
}

// Logs returns an iterator over the resource logs in the time descending order.
func (s *Store) Logs() iter.Seq[models.Log] {
	return s.logs.All(DescendingOrder)
}

// LogCount returns the count stored in the logs.
func (s *Store) LogCount() int {
	return int(s.logs.Count())
}

// MetricList returns every metric that has a point in [from, to], sorted by service and name.
// A zero from or to is unbounded.
func (s *Store) MetricList(from, to time.Time) []MetricInfo {
	return s.metrics.list(from, to)
}

// MetricSeries returns all stored points of a metric, one series per set of attribute values.
// ok is false if the service never reported the metric.
func (s *Store) MetricSeries(service, name string) (descriptor MetricDescriptor, series []MetricSeries, ok bool) {
	return s.metrics.series(service, name)
}

// TraceSummaries returns a summary of every stored trace, newest first.
func (s *Store) TraceSummaries() []TraceSummary {
	return s.traces.summaries()
}

// Trace returns the spans of a trace sorted by start time. ok is false for an unknown trace.
func (s *Store) Trace(traceID string) (spans []Span, ok bool) {
	return s.traces.trace(traceID)
}

// Services returns the recognized resources by the collector.
func (s *Store) Services() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r := make([]string, 0, len(s.resources))
	for k := range s.resources {
		r = append(r, k)
	}
	return r
}

// RingBuffer implements the underlying in-memory data structure.
type RingBuffer[T any] struct {
	elements []T
	mut      sync.RWMutex

	head, count uint
}

// ReturnOrder outlines the order in which the iterator returns the elements.
type ReturnOrder int

const (
	// DescendingOrder is the default order in which are records returned. From the latest to the oldest.
	DescendingOrder ReturnOrder = iota
	// AscendingOrder is the default order in which are records returned. From the newest to the
	AscendingOrder
)

// All returns an iterator over the elements of the RingBuffer in the given order. The elements
// are snapshotted under lock at call time, so the iterator is safe to use even while the buffer
// is concurrently appended to.
func (b *RingBuffer[T]) All(order ReturnOrder) iter.Seq[T] {
	b.mut.RLock()
	snapshot := make([]T, 0, b.count)
	b.scan(order, func(el T) bool {
		snapshot = append(snapshot, el)
		return true
	})
	b.mut.RUnlock()

	return func(yield func(T) bool) {
		for _, el := range snapshot {
			if !yield(el) {
				return
			}
		}
	}
}

// Scan returns an iterator over the elements in the given order without copying them. It holds
// the read lock for the duration of the loop, so the loop body must not append to the buffer.
func (b *RingBuffer[T]) Scan(order ReturnOrder) iter.Seq[T] {
	return func(yield func(T) bool) {
		b.mut.RLock()
		defer b.mut.RUnlock()
		b.scan(order, yield)
	}
}

// scan calls yield for each element in the given order until it returns false. The caller holds
// the lock.
func (b *RingBuffer[T]) scan(order ReturnOrder, yield func(T) bool) {
	l := uint(len(b.elements))
	count := b.count
	oldest := uint(0)
	if count == l {
		oldest = b.head
	}

	if order == AscendingOrder {
		for i, c := oldest, uint(0); c < count; i, c = (i+1)%l, c+1 {
			if !yield(b.elements[i]) {
				return
			}
		}
		return
	}
	newest := (oldest + count + l - 1) % l
	for i, c := newest, uint(0); c < count; i, c = (i+l-1)%l, c+1 {
		if !yield(b.elements[i]) {
			return
		}
	}
}

// NewRingBuffer returns the instance of a ring buffer.
func NewRingBuffer[T any](size uint) *RingBuffer[T] {
	return &RingBuffer[T]{elements: make([]T, size)}
}

// Append adds a latest record to the buffer. If the buffer is full, it overwrites the oldest
// record and returns it with overwritten set. This operation does not error out.
func (b *RingBuffer[T]) Append(element T) (oldest T, overwritten bool) {
	b.mut.Lock()
	defer b.mut.Unlock()
	l := uint(len(b.elements))
	if b.count == l {
		oldest, overwritten = b.elements[b.head], true
	}
	b.elements[b.head] = element // overwrite the existing element
	b.head = (b.head + 1) % l
	if b.count < l {
		b.count++
	}
	return oldest, overwritten
}

// Count returns the number of elements in a ring buffer, or the
func (b *RingBuffer[T]) Count() uint {
	b.mut.RLock()
	defer b.mut.RUnlock()
	return b.count
}

// Full returns true if the count is the length of the ring buffer.
func (b *RingBuffer[T]) Full() bool {
	b.mut.RLock()
	defer b.mut.RUnlock()
	return b.count == uint(len(b.elements))
}
