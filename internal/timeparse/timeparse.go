// Package timeparse reads the times that the API and the MCP tools accept: a duration ago
// ("10m", "1h30m", "2d"), an RFC 3339 time, or Unix milliseconds.
package timeparse

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// daysPrefix matches a leading day count, which time.ParseDuration doesn't know: "2d", "1d12h".
var daysPrefix = regexp.MustCompile(`^(\d+)d(.*)$`)

// Parse reads value as a point in time:
//
//   - a duration ago, relative to now: "10m", "1h30m", "2d", "1d12h"; "now" is now
//   - an RFC 3339 time: "2026-11-17T22:38:09Z", "2026-11-17T22:38:09+01:00"
//   - Unix milliseconds: "1763419089000" (what the UI sends)
//
// An empty value is the zero time, meaning "unbounded".
func Parse(value string, now time.Time) (time.Time, error) {
	value = strings.TrimSpace(value)
	switch {
	case value == "":
		return time.Time{}, nil
	case value == "now":
		return now, nil
	case isDigits(value):
		ms, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return time.Time{}, invalid(value)
		}
		return time.UnixMilli(ms), nil
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t, nil
	}
	if ago, ok := parseAgo(value); ok {
		return now.Add(-ago), nil
	}
	return time.Time{}, invalid(value)
}

// parseAgo reads a non-negative duration with an optional leading day count.
func parseAgo(value string) (time.Duration, bool) {
	var days time.Duration
	if m := daysPrefix.FindStringSubmatch(value); m != nil {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			return 0, false
		}
		days, value = time.Duration(n)*24*time.Hour, m[2]
		if value == "" {
			return days, true
		}
	}
	d, err := time.ParseDuration(value)
	if err != nil || d < 0 {
		return 0, false
	}
	return days + d, true
}

func isDigits(value string) bool {
	return strings.IndexFunc(value, func(r rune) bool { return r < '0' || r > '9' }) == -1
}

func invalid(value string) error {
	return fmt.Errorf(`%q is not a time: use a duration ago ("10m", "2h", "1d"), an RFC 3339 time or Unix milliseconds`, value)
}
