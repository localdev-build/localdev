package timeparse

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse(t *testing.T) {
	now := time.Date(2026, 11, 17, 22, 0, 0, 0, time.UTC)
	tests := []struct {
		value string
		want  time.Time
	}{
		{"", time.Time{}},
		{"now", now},
		{"10m", now.Add(-10 * time.Minute)},
		{" 1h30m ", now.Add(-90 * time.Minute)},
		{"2d", now.Add(-48 * time.Hour)},
		{"1d12h", now.Add(-36 * time.Hour)},
		{"45s", now.Add(-45 * time.Second)},
		{"2026-11-17T21:30:00Z", time.Date(2026, 11, 17, 21, 30, 0, 0, time.UTC)},
		{"2026-11-17T22:30:00+01:00", time.Date(2026, 11, 17, 21, 30, 0, 0, time.UTC)},
		{"1763416800000", time.UnixMilli(1763416800000)},
		{"10", time.UnixMilli(10)}, // a bare number is always Unix milliseconds
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			got, err := Parse(tt.value, now)
			require.NoError(t, err)
			assert.True(t, tt.want.Equal(got), "Parse(%q) = %v, want %v", tt.value, got, tt.want)
		})
	}
}

func TestParseRejects(t *testing.T) {
	for _, value := range []string{"yesterday", "-10m", "d", "1d-2h", "2026-11-17", "10 minutes"} {
		t.Run(value, func(t *testing.T) {
			_, err := Parse(value, time.Now())
			assert.Error(t, err)
		})
	}
}
