package models

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTraceAndSpanIDs(t *testing.T) {
	traceID := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0xff}
	assert.Equal(t, "0102030405060708090a0b0c0d0e0fff", TraceID(traceID))
	assert.Equal(t, "", TraceID(nil), "missing")
	assert.Equal(t, "", TraceID(make([]byte, 16)), "all zeros")
	assert.Equal(t, "", TraceID(traceID[:8]), "too short")
	assert.Equal(t, "", TraceID(append(traceID, 1)), "too long")

	assert.Equal(t, "0102030405060708", SpanID(traceID[:8]))
	assert.Equal(t, "", SpanID(make([]byte, 8)), "all zeros")
	assert.Equal(t, "", SpanID(traceID), "a trace ID is not a span ID")
}
