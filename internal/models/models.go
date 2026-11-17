package models

import (
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	otelv1pb "go.opentelemetry.io/proto/otlp/common/v1"
	colsv1pb "go.opentelemetry.io/proto/otlp/logs/v1"
)

// LogLevel represents the level of the log that was emitted.
type LogLevel int

const (
	Invalid LogLevel = iota
	Trace
	Debug
	Info
	Warn
	Error
	Fatal
)

// String returns the lowercase string representation of the level.
func (l LogLevel) String() string {
	switch l {
	case Trace:
		return "trace"
	case Debug:
		return "debug"
	case Info:
		return "info"
	case Warn:
		return "warn"
	case Error:
		return "error"
	case Fatal:
		return "fatal"
	default:
		log.Error().Msg("invalid log level!")
		return "unknown"
	}
}

// MapToLogLevel returns the appropriate level.
// ParseLogLevel reads a level name (trace, debug, info, warn, error, fatal; any case).
func ParseLogLevel(name string) (LogLevel, bool) {
	for level := Trace; level <= Fatal; level++ {
		if strings.EqualFold(strings.TrimSpace(name), level.String()) {
			return level, true
		}
	}
	return Invalid, false
}

func MapToLogLevel(s string) LogLevel {
	switch s {
	case "trace":
		return Trace
	case "debug":
		return Debug
	case "info":
		return Info
	case "warn":
		return Warn
	case "error":
		return Error
	case "fatal":
		return Fatal
	default:
		log.Error().Msgf("invalid log level: %s", s)
		return Invalid
	}
}

// Logline represents the internal representation of a log.
type Logline struct {
	ID        string
	Timestamp time.Time
	Level     LogLevel
	Service   string
	Message   string

	// TraceID and SpanID (lowercase hex) link the log to the span it was written in; empty
	// if it wasn't written inside a trace.
	TraceID, SpanID string

	// Attributes optional attributes associated with the log line.
	Attributes map[string]any
}

const (
	ServiceName = "service.name"
)

// Log is the internal representation of a log.
type Log struct {
	ID            string
	Time          time.Time
	Service       string
	SeverityLevel string
	Message       string

	// TraceID and SpanID are lowercase hex; empty when the log wasn't written inside a span.
	TraceID    string
	SpanID     string
	Attributes map[string]any
}

func MapToLog(r *colsv1pb.LogRecord) Log {
	// The time the event happened; the time the log was collected only if that is unknown.
	timestamp := r.TimeUnixNano
	if timestamp == 0 {
		timestamp = r.ObservedTimeUnixNano
	}

	attributes := RemapAttributes(r.Attributes)
	serviceName := "<<unknown>>"
	if service, ok := attributes[ServiceName]; ok {
		name, ok := service.(string)
		if !ok {
			log.Warn().Msg("service name not provided")
		} else {
			serviceName = name
		}
	}

	return Log{
		Time:          time.Unix(0, int64(timestamp)),
		TraceID:       TraceID(r.TraceId),
		SpanID:        SpanID(r.SpanId),
		SeverityLevel: mapSeverityLevel(r.SeverityNumber),
		Service:       serviceName,
		Message:       r.Body.GetStringValue(),
		Attributes:    attributes,
	}
}

// mapSeverityLevel tries to normalize
func mapSeverityLevel(s colsv1pb.SeverityNumber) string {
	switch s {
	case 1, 2, 3, 4:
		// 1:  "SEVERITY_NUMBER_TRACE",
		// 2:  "SEVERITY_NUMBER_TRACE2",
		// 3:  "SEVERITY_NUMBER_TRACE3",
		// 4:  "SEVERITY_NUMBER_TRACE4",
		return "trace"

	case 5, 6, 7, 8:
		// 5:  "SEVERITY_NUMBER_DEBUG",
		// 6:  "SEVERITY_NUMBER_DEBUG2",
		// 7:  "SEVERITY_NUMBER_DEBUG3",
		// 8:  "SEVERITY_NUMBER_DEBUG4",
		return "debug"
	case 9, 10, 11, 12:
		// 9:  "SEVERITY_NUMBER_INFO",
		// 10: "SEVERITY_NUMBER_INFO2",
		// 11: "SEVERITY_NUMBER_INFO3",
		// 12: "SEVERITY_NUMBER_INFO4",
		return "info"
	case 13, 14, 15, 16:
		// 13: "SEVERITY_NUMBER_WARN",
		// 14: "SEVERITY_NUMBER_WARN2",
		// 15: "SEVERITY_NUMBER_WARN3",
		// 16: "SEVERITY_NUMBER_WARN4",
		return "warn"
	case 17, 18, 19, 20:
		// 17: "SEVERITY_NUMBER_ERROR",
		// 18: "SEVERITY_NUMBER_ERROR2",
		// 19: "SEVERITY_NUMBER_ERROR3",
		// 20: "SEVERITY_NUMBER_ERROR4",
		return "error"
	case 21, 22, 23, 24:

		// 21: "SEVERITY_NUMBER_FATAL",
		// 22: "SEVERITY_NUMBER_FATAL2",
		// 23: "SEVERITY_NUMBER_FATAL3",
		// 24: "SEVERITY_NUMBER_FATAL4",
		return "fatal"
	default: // 	0:  "SEVERITY_NUMBER_UNSPECIFIED",
		return "info"
	}
}

// Span is the internal representation of a trace.
type Span struct {
	Attributes map[string]any
}

// RemapAttributes converts OTLP attributes to a map of plain Go values.
func RemapAttributes(attributes []*otelv1pb.KeyValue) map[string]any {
	r := map[string]any{}
	for i := range attributes {
		kv := attributes[i]
		r[kv.Key] = UnwrapProtoValue(kv.Value)
	}

	return r
}

func UnwrapProtoValue(value *otelv1pb.AnyValue) any {
	if value == nil {
		return nil
	}

	switch value.Value.(type) {
	case *otelv1pb.AnyValue_BoolValue:
		return value.GetBoolValue()
	case *otelv1pb.AnyValue_DoubleValue:
		return value.GetDoubleValue()
	case *otelv1pb.AnyValue_StringValue:
		return value.GetStringValue()
	case *otelv1pb.AnyValue_IntValue:
		return value.GetIntValue()
	case *otelv1pb.AnyValue_ArrayValue:
		valuesList := value.GetArrayValue().Values
		l := []any{}
		for _, el := range valuesList {
			l = append(l, UnwrapProtoValue(el))
		}
		return l
	case *otelv1pb.AnyValue_BytesValue:
		return value.GetBytesValue()
	case *otelv1pb.AnyValue_KvlistValue:
		kvaluesList := value.GetKvlistValue().Values
		m := map[string]any{}
		for _, v := range kvaluesList {
			m[v.Key] = UnwrapProtoValue(v.Value)
		}
		return m
	default:
		log.Warn().Msg("malformed proto value!")
		return nil
	}
}
