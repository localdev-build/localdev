package store

import (
	"fmt"
	"testing"
	"time"
)

// fullMetricStore returns a store with a full 1M-point buffer (the size main.go uses), spread
// over 300 series of 30 metrics.
func fullMetricStore(b *testing.B) *metricStore {
	b.Helper()
	s := newMetricStore(1_000_000)
	for i := range 1_000_000 {
		metric, series := i%30, i%300
		s.append("api", gauge(fmt.Sprintf("m%d", metric),
			protoNumber(t0.Add(time.Duration(i)*time.Millisecond), float64(i), "series", fmt.Sprint(series))))
	}
	return s
}

func BenchmarkMetricSeriesOnFullBuffer(b *testing.B) {
	s := fullMetricStore(b)
	for b.Loop() {
		s.series("api", "m7")
	}
}

func BenchmarkMetricListOnFullBuffer(b *testing.B) {
	s := fullMetricStore(b)
	for b.Loop() {
		s.list(time.Time{}, time.Time{})
	}
}
