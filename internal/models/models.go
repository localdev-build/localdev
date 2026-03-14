package models

import (
	"time"

	"github.com/rs/zerolog/log"

	otelv1pb "go.opentelemetry.io/proto/otlp/common/v1"
	colsv1pb "go.opentelemetry.io/proto/otlp/logs/v1"
	metricsv1pb "go.opentelemetry.io/proto/otlp/metrics/v1"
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

	TraceID    []byte
	SpanID     []byte
	Attributes map[string]any
}

func MapToLog(r *colsv1pb.LogRecord) Log {
	ns := int64(r.ObservedTimeUnixNano) % 1_000_000_000
	s := int64(r.ObservedTimeUnixNano) / 1_000_000_000

	attributes := remapToAttributes(r.Attributes)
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
		Time:          time.Unix(s, ns),
		TraceID:       r.TraceId,
		SpanID:        r.SpanId,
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

type TimeInterval struct {
	StartTime time.Time
	EndTime   time.Time
}

func (t TimeInterval) Empty() bool {
	return t.StartTime.IsZero() && t.EndTime.IsZero()
}

type Datapoint struct {
	StartTime time.Time
	Time      time.Time
	// Value is either an int64, float64, or nil
	Value      any
	Attributes map[string]any
}

type metricValue interface {
	isMetricValue()
	String() string
}

type GaugeData struct {
	Datapoints []Datapoint
}

func (g *GaugeData) isMetricValue() {}
func (g *GaugeData) String() string { return "" }

type HistogramDatapoint struct {
	StartTime      time.Time
	Time           time.Time
	Count          uint64
	Max            *float64
	Min            *float64
	Sum            *float64
	BucketCounts   []uint64
	ExplicitBounds []float64
	Attributes     map[string]any
}

type HistogramData struct {
	Datapoints  []HistogramDatapoint
	Aggregation AggregationType
}

func (h *HistogramData) isMetricValue() {}
func (g *HistogramData) String() string { return "" }

type ExponentialHistogramDatapointBucket struct {
	Offset       int32
	BucketCounts []uint64
}

type ExponentialHistogramDatapoint struct {
	StartTime     time.Time
	Time          time.Time
	Scale         int32
	Count         uint64
	Max           *float64
	Min           *float64
	Sum           *float64
	Positive      *ExponentialHistogramDatapointBucket
	Negative      *ExponentialHistogramDatapointBucket
	Attributes    map[string]any
	ZeroCount     uint64
	ZeroThreshold float64
}

type ExponentialHistogramData struct {
	Datapoints []ExponentialHistogramDatapoint
	Attributes map[string]any
}

func (h *ExponentialHistogramData) isMetricValue() {}
func (g *ExponentialHistogramData) String() string { return "" }

type QuantileValue struct {
	Quantile, Value float64
}

type SummaryDatapoint struct {
	StartTime  time.Time
	Time       time.Time
	Count      uint64
	Sum        float64
	Quantiles  []QuantileValue
	Attributes map[string]any
}

// AggregationType outlines how the datapoints are aggregated.
type AggregationType int

const (
	DeltaAggregationType AggregationType = iota
	CumulativeAggregationType
)

type SumData struct {
	Monotonic   bool
	Aggregation AggregationType
	Datapoints  []Datapoint
}

func (s *SumData) isMetricValue() {}
func (g *SumData) String() string { return "" }

type SummaryData struct {
	Datapoints []SummaryDatapoint
}

func (s *SummaryData) isMetricValue() {}
func (g *SummaryData) String() string { return "" }

// Metric is the internal representation of a metric.
type Metric struct {
	ID          string
	Service     string
	Description string
	Name        string
	Unit        string
	Timestamp   time.Time
	Value       metricValue
	Metadata    map[string]any
	TimeInterval
}

// MapToMetric maps the raw OTel Metric protobuf into our internal representation.
func MapToMetric(m *metricsv1pb.Metric) Metric {
	metricValue, timeInterval := remapMetricsValue(m)
	return Metric{
		Name:         m.Name,
		Unit:         m.Unit,
		Description:  m.Description,
		Value:        metricValue,
		TimeInterval: timeInterval,
		Metadata:     remapToAttributes(m.Metadata),
	}
}

func remapMetricsValue(m *metricsv1pb.Metric) (metricValue, TimeInterval) {
	switch val := m.Data.(type) {
	case *metricsv1pb.Metric_Sum:
		datapoints := remapDatapoints(val.Sum.DataPoints)
		aggregationType := DeltaAggregationType
		if val.Sum.AggregationTemporality == metricsv1pb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE {
			aggregationType = CumulativeAggregationType
		}

		timeInterval := TimeInterval{}
		if len(datapoints) > 0 {
			timeInterval.StartTime = datapoints[0].StartTime
			timeInterval.EndTime = datapoints[len(datapoints)-1].StartTime
		}

		return &SumData{
			Monotonic:   val.Sum.IsMonotonic,
			Aggregation: aggregationType,
			Datapoints:  datapoints,
		}, timeInterval

	case *metricsv1pb.Metric_Gauge:
		datapoints := remapDatapoints(val.Gauge.DataPoints)
		timeInterval := TimeInterval{}

		if len(datapoints) > 0 {
			timeInterval.StartTime = datapoints[0].StartTime
			timeInterval.EndTime = datapoints[len(datapoints)-1].StartTime
		}

		return &GaugeData{Datapoints: datapoints}, timeInterval
	case *metricsv1pb.Metric_Summary:
		datapoints := make([]SummaryDatapoint, 0, len(val.Summary.DataPoints))
		for _, datapoint := range val.Summary.DataPoints {
			timeSeconds := datapoint.TimeUnixNano / 1_000_000_000
			timeNanoseconds := datapoint.TimeUnixNano % 1_000_000_000

			startTimeSeconds := datapoint.StartTimeUnixNano / 1_000_000_000
			startTimeNanoseconds := datapoint.StartTimeUnixNano % 1_000_000_000

			quantiles := make([]QuantileValue, 0, len(datapoint.QuantileValues))
			for quantileIdx := range datapoint.QuantileValues {
				quantiles = append(quantiles, QuantileValue{
					Quantile: datapoint.QuantileValues[quantileIdx].Quantile,
					Value:    datapoint.QuantileValues[quantileIdx].Value,
				})
			}

			datapoints = append(datapoints, SummaryDatapoint{
				Time:       time.Unix(int64(timeSeconds), int64(timeNanoseconds)),
				StartTime:  time.Unix(int64(startTimeSeconds), int64(startTimeNanoseconds)),
				Count:      datapoint.Count,
				Sum:        datapoint.Sum,
				Attributes: remapToAttributes(datapoint.Attributes),
				Quantiles:  quantiles,
			})
		}

		timeInterval := TimeInterval{}
		if len(datapoints) > 0 {
			timeInterval.StartTime = datapoints[0].StartTime
			timeInterval.EndTime = datapoints[len(datapoints)-1].StartTime
		}

		return &SummaryData{Datapoints: datapoints}, timeInterval
	case *metricsv1pb.Metric_Histogram:
		aggregationType := DeltaAggregationType
		if val.Histogram.AggregationTemporality == metricsv1pb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE {
			aggregationType = CumulativeAggregationType
		}

		datapoints := make([]HistogramDatapoint, 0, len(val.Histogram.DataPoints))
		for _, datapoint := range val.Histogram.DataPoints {
			timeSeconds := datapoint.TimeUnixNano / 1_000_000_000
			timeNanoseconds := datapoint.TimeUnixNano % 1_000_000_000

			startTimeSeconds := datapoint.StartTimeUnixNano / 1_000_000_000
			startTimeNanoseconds := datapoint.StartTimeUnixNano % 1_000_000_000

			// skipping datapoint.Flags
			datapoints = append(datapoints, HistogramDatapoint{
				StartTime:      time.Unix(int64(startTimeSeconds), int64(startTimeNanoseconds)),
				Time:           time.Unix(int64(timeSeconds), int64(timeNanoseconds)),
				Count:          datapoint.Count,
				BucketCounts:   datapoint.BucketCounts,
				Max:            datapoint.Max,
				Min:            datapoint.Min,
				Sum:            datapoint.Sum,
				ExplicitBounds: datapoint.ExplicitBounds,
				Attributes:     remapToAttributes(datapoint.Attributes),
			})
		}

		timeInterval := TimeInterval{}
		if len(datapoints) > 0 {
			timeInterval.StartTime = datapoints[0].StartTime
			timeInterval.EndTime = datapoints[len(datapoints)-1].StartTime
		}

		return &HistogramData{Datapoints: datapoints, Aggregation: aggregationType}, timeInterval
	case *metricsv1pb.Metric_ExponentialHistogram:
		datapoints := make([]ExponentialHistogramDatapoint, 0, len(val.ExponentialHistogram.DataPoints))
		for _, datapoint := range val.ExponentialHistogram.DataPoints {
			timeSeconds := datapoint.TimeUnixNano / 1_000_000_000
			timeNanoseconds := datapoint.TimeUnixNano % 1_000_000_000

			startTimeSeconds := datapoint.StartTimeUnixNano / 1_000_000_000
			startTimeNanoseconds := datapoint.StartTimeUnixNano % 1_000_000_000

			var negative *ExponentialHistogramDatapointBucket
			if datapoint.Negative != nil {
				negative = &ExponentialHistogramDatapointBucket{
					Offset:       datapoint.Negative.Offset,
					BucketCounts: datapoint.Negative.BucketCounts,
				}
			}
			var positive *ExponentialHistogramDatapointBucket
			if datapoint.Positive != nil {
				positive = &ExponentialHistogramDatapointBucket{
					Offset:       datapoint.Positive.Offset,
					BucketCounts: datapoint.Positive.BucketCounts,
				}
			}

			datapoints = append(datapoints, ExponentialHistogramDatapoint{
				StartTime:     time.Unix(int64(startTimeSeconds), int64(startTimeNanoseconds)),
				Time:          time.Unix(int64(timeSeconds), int64(timeNanoseconds)),
				Scale:         datapoint.Scale,
				Count:         datapoint.Count,
				Min:           datapoint.Min,
				Max:           datapoint.Max,
				Sum:           datapoint.Sum,
				Negative:      negative,
				Positive:      positive,
				Attributes:    remapToAttributes(datapoint.Attributes),
				ZeroCount:     datapoint.ZeroCount,
				ZeroThreshold: datapoint.ZeroThreshold,
			})
		}

		timeInterval := TimeInterval{}
		if len(datapoints) > 0 {
			timeInterval.StartTime = datapoints[0].StartTime
			timeInterval.EndTime = datapoints[len(datapoints)-1].StartTime
		}

		return &ExponentialHistogramData{Datapoints: datapoints}, timeInterval
	default:
		log.Debug().Msg("received empty metrics value")
		return nil, TimeInterval{}
	}
}

func remapDatapoints(datapoints []*metricsv1pb.NumberDataPoint) []Datapoint {
	result := make([]Datapoint, 0, len(datapoints))
	for _, datapoint := range datapoints {
		timeSeconds := datapoint.TimeUnixNano / 1_000_000_000
		timeNanoseconds := datapoint.TimeUnixNano % 1_000_000_000

		startTimeSeconds := datapoint.StartTimeUnixNano / 1_000_000_000
		startTimeNanoseconds := datapoint.StartTimeUnixNano % 1_000_000_000

		var value any
		switch v := datapoint.Value.(type) {
		case *metricsv1pb.NumberDataPoint_AsDouble:
			value = v.AsDouble
		case *metricsv1pb.NumberDataPoint_AsInt:
			value = v.AsInt
		}

		result = append(result, Datapoint{
			StartTime:  time.Unix(int64(startTimeSeconds), int64(startTimeNanoseconds)),
			Time:       time.Unix(int64(timeSeconds), int64(timeNanoseconds)),
			Attributes: remapToAttributes(datapoint.Attributes),
			Value:      value,
		})
	}
	return result
}

// Span is the internal representation of a trace.
type Span struct {
	Attributes map[string]any
}

func remapToAttributes(attributes []*otelv1pb.KeyValue) map[string]any {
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
