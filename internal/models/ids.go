package models

import "go.opentelemetry.io/otel/trace"

// TraceID returns an OTLP trace ID in lowercase hex. It is "" when the ID is missing, isn't
// 16 bytes long, or is all zeros (OTLP's "not part of a trace").
func TraceID(b []byte) string {
	if len(b) != len(trace.TraceID{}) {
		return ""
	}
	if id := trace.TraceID(b); id.IsValid() {
		return id.String()
	}
	return ""
}

// SpanID returns an OTLP span ID in lowercase hex. It is "" when the ID is missing, isn't
// 8 bytes long, or is all zeros.
func SpanID(b []byte) string {
	if len(b) != len(trace.SpanID{}) {
		return ""
	}
	if id := trace.SpanID(b); id.IsValid() {
		return id.String()
	}
	return ""
}
