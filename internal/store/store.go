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

	metrics *RingBuffer[*metricsv1pb.ResourceMetrics]
	traces  *RingBuffer[*tracesv1pb.ResourceSpans]

	logs     *RingBuffer[models.Log]
	_metrics *RingBuffer[models.Metric]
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
type MetricCount = uint
type TraceCount = uint

// New returns a new instance of a Store.
func New(logsSize LogCount, metricsSize MetricCount, traceSize TraceCount) (*Store, error) {
	if logsSize == 0 {
		return nil, errors.New("invalid size of the logs buffer")
	}
	if metricsSize == 0 {
		return nil, errors.New("invalid size of the metrics buffer")
	}
	if traceSize == 0 {
		return nil, errors.New("invalid size of the trace buffer")
	}

	return &Store{
		resources: map[string]resourceInfo{},
		metrics:   NewRingBuffer[*metricsv1pb.ResourceMetrics](metricsSize),
		traces:    NewRingBuffer[*tracesv1pb.ResourceSpans](traceSize),

		logs:     NewRingBuffer[models.Log](logsSize),
		_metrics: NewRingBuffer[models.Metric](metricsSize * 10),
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
					log.Debug().Msgf("log (span: %s, trace:%s): %s %s", string(l.SpanID), string(l.TraceID),
						l.SeverityLevel, l.Message)

					s.logs.Append(l)
				}
			}
		}

		s.updateResourceInformation(serviceName, logResource)
	}
}

func (s *Store) updateResourceInformation(service string, rt resourceType) {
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
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resources[service] = info
}

// AppendMetrics appends the metrics into the underlying store.
func (s *Store) AppendMetrics(metrics []*metricsv1pb.ResourceMetrics) {
	for idx := range metrics {
		if metrics[idx].Resource == nil {
			log.Warn().Msg("dropping metrics with no resource associated with them")
			continue
		}

		resourceAttributes := metrics[idx].Resource.Attributes
		metricsAttributes := map[string]any{}
		serviceName := "<unknown>"
		for attributeIdx := range resourceAttributes {
			key := resourceAttributes[attributeIdx].Key
			value := resourceAttributes[attributeIdx].Value
			if key == "service.name" && value != nil {
				serviceName = value.GetStringValue()
			}
			metricsAttributes[key] = models.UnwrapProtoValue(value)
		}

		log.Debug().Msgf("metrics attributes: %+v", metricsAttributes)

		if metrics[idx].ScopeMetrics != nil {
			scopedMetrics := metrics[idx].ScopeMetrics

			for _, scopedMetric := range scopedMetrics {
				for idx := range scopedMetric.Metrics {
					randID := rand.Int63()

					m := models.MapToMetric(scopedMetric.Metrics[idx])
					m.ID = fmt.Sprintf("%d", randID)
					m.Service = serviceName
					m.Metadata = metricsAttributes

					log.Debug().Msgf("received metric %s %s %s desc: %s", m.Service, m.Name, m.Unit, m.Description)

					s._metrics.Append(m)
				}
			}
		}
		s.metrics.Append(metrics[idx])
	}
}

// AppendTraces appends the traces in the underlying store.
func (s *Store) AppendTraces(traces []*tracesv1pb.ResourceSpans) {
	for idx := range traces {
		if traces[idx].Resource == nil {
			log.Warn().Msg("dropping traced with no resource associated with them")
			continue
		}

		attributes := traces[idx].Resource.Attributes
		for attributeIdx := range attributes {
			if attributes[attributeIdx].Key == "service.name" && attributes[attributeIdx].Value != nil {
				// val := attributes[attributeIdx].GetValue().GetStringValue()
				// log.Debug().Msgf("service.name value: %s", val)
			}
		}

		s.traces.Append(traces[idx])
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

// Metrics returns an iterator over the resource metrics in the time descending order.
func (s *Store) Metrics() iter.Seq[models.Metric] {
	return s._metrics.All(DescendingOrder)
}

// Traces returns an iterator over the resource spans in the time descending order.
func (s *Store) Traces() iter.Seq[*tracesv1pb.ResourceSpans] {
	return s.traces.All(DescendingOrder)
}

// Services returns the recognized resources by the collector.
func (s *Store) Services() []string {
	s.mu.RLock()
	r := make([]string, 0, len(s.resources))
	idx := 0
	for k := range s.resources {
		r[idx] = k
		idx += 1
	}
	defer s.mu.RUnlock()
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

// All returns an iterator over the elements of the RingBuffer in the descending order
// (from the newest to the latest). The elements are snapshotted under lock at call time,
// so the iterator is safe to use even while the buffer is concurrently appended to.
func (b *RingBuffer[T]) All(order ReturnOrder) iter.Seq[T] {
	b.mut.RLock()
	defer b.mut.RUnlock()

	l := uint(len(b.elements))
	count := b.count
	oldest := uint(0)
	if count == l {
		oldest = b.head
	}

	snapshot := make([]T, count)
	if order == AscendingOrder {
		for i, c := oldest, uint(0); c < count; i, c = (i+1)%l, c+1 {
			snapshot[c] = b.elements[i]
		}
	} else {
		newest := (oldest + count - 1) % l
		for i, c := newest, uint(0); c < count; i, c = (i+l-1)%l, c+1 {
			snapshot[c] = b.elements[i]
		}
	}

	return func(yield func(T) bool) {
		for _, el := range snapshot {
			if !yield(el) {
				return
			}
		}
	}
}

// NewRingBuffer returns the instance of a ring buffer.
func NewRingBuffer[T any](size uint) *RingBuffer[T] {
	return &RingBuffer[T]{elements: make([]T, size)}
}

// Append adds a latest record to the buffer. If the record is full, it will overwrite the oldest record.
// This operation does not error out.
func (b *RingBuffer[T]) Append(element T) {
	b.mut.Lock()
	defer b.mut.Unlock()
	l := uint(len(b.elements))
	b.elements[b.head] = element // overwrite the existing element
	b.head = (b.head + 1) % l
	if b.count < l {
		b.count++
	}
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
