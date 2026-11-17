package scaffolding

import (
	"github.com/rs/zerolog"
	"go.opentelemetry.io/otel/attribute"
	otellog "go.opentelemetry.io/otel/log"
)

// otelZerologHook forwards zerolog events to an OpenTelemetry logger. It replaces the
// never-released go.opentelemetry.io/contrib/bridges/otelzerolog, which no longer builds against
// the stable OTel log API. Like that bridge, it sends the message and severity only: zerolog
// doesn't expose an event's fields to hooks.
type otelZerologHook struct {
	logger otellog.Logger
}

func newOtelZerologHook(name string, provider otellog.LoggerProvider) otelZerologHook {
	return otelZerologHook{logger: provider.Logger(name)}
}

// Run implements zerolog.Hook.
func (h otelZerologHook) Run(e *zerolog.Event, level zerolog.Level, msg string) {
	var r otellog.Record
	r.SetSeverity(zerologSeverity(level))
	r.SetSeverityText(level.String())
	r.SetBody(attribute.StringValue(msg))
	h.logger.Emit(e.GetCtx(), r)
}

func zerologSeverity(level zerolog.Level) otellog.Severity {
	switch level {
	case zerolog.TraceLevel:
		return otellog.SeverityTrace
	case zerolog.DebugLevel:
		return otellog.SeverityDebug
	case zerolog.InfoLevel:
		return otellog.SeverityInfo
	case zerolog.WarnLevel:
		return otellog.SeverityWarn
	case zerolog.ErrorLevel:
		return otellog.SeverityError
	case zerolog.FatalLevel:
		return otellog.SeverityFatal
	case zerolog.PanicLevel:
		return otellog.SeverityFatal4
	default:
		return otellog.SeverityUndefined
	}
}
