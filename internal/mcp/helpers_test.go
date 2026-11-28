package mcp

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/localdev-build/localdev/internal/models"
	"github.com/localdev-build/localdev/internal/project"
	"github.com/localdev-build/localdev/internal/search"
	"github.com/localdev-build/localdev/internal/store"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

// statusNow is the fixed "now" of the tests in this package.
var statusNow = time.Date(2026, 11, 27, 15, 13, 14, 0, time.UTC)

// fakeProjectReporter returns fixed statuses and output instead of running processes.
type fakeProjectReporter struct {
	services  map[string]project.BinaryStatus
	collector project.BinaryStatus
	startedAt time.Time
	// outputs holds what each service wrote, by stream. A service without an entry has no output
	// files (an empty Path); one with an entry but no lines for a stream wrote nothing to it.
	outputs map[string]map[project.OutputStream][]string
	// outputErr, when set, is what ServiceOutput returns for every service the project has.
	outputErr error
	// pastRuns are the earlier runs of restarted services.
	pastRuns map[string][]project.BinaryStatus
}

func (r fakeProjectReporter) ServiceStatuses() map[string]project.BinaryStatus { return r.services }
func (r fakeProjectReporter) CollectorStatus() project.BinaryStatus            { return r.collector }
func (r fakeProjectReporter) StartedAt() time.Time                             { return r.startedAt }
func (r fakeProjectReporter) PastServiceRuns() map[string][]project.BinaryStatus {
	return r.pastRuns
}

// ServiceOutput behaves like the curator's: unknown services are ErrUnknownService, it returns the
// last maxLines lines and sets Truncated when there are more, and every call gets its own slice.
func (r fakeProjectReporter) ServiceOutput(name string, stream project.OutputStream, maxLines int) (project.ServiceOutput, error) {
	if _, ok := r.services[name]; !ok {
		return project.ServiceOutput{}, fmt.Errorf("%w %q", project.ErrUnknownService, name)
	}
	if r.outputErr != nil {
		return project.ServiceOutput{}, r.outputErr
	}
	output := project.ServiceOutput{Service: name, Stream: stream}
	streams, ok := r.outputs[name]
	if !ok {
		return output, nil
	}
	output.Path = fakeOutputPath(name, stream)
	lines := streams[stream]
	if len(lines) > maxLines {
		lines, output.Truncated = lines[len(lines)-maxLines:], true
	}
	output.Lines = slices.Clone(lines)
	return output, nil
}

// fakeOutputPath names output files the way ldev does: worker-err.log, worker-out.log.
func fakeOutputPath(service string, stream project.OutputStream) string {
	suffix := "out"
	if stream == project.Stderr {
		suffix = "err"
	}
	return fmt.Sprintf("/tmp/localdev-test/%s-%s.log", service, suffix)
}

// useUTCAsLocal makes the output the same on every machine: the tools print local times.
func useUTCAsLocal(t *testing.T) {
	t.Helper()
	previous := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = previous })
}

// fakeTelemetrySearcher returns fixed logs and traces, newest first like the search engine, and
// keeps the options of the last searches, so a test can check what the tool asked for. It doesn't
// filter: that's the search engine's job, and it has its own tests.
type fakeTelemetrySearcher struct {
	logs []models.Logline
	// err, when set, is what every log search returns.
	err            error
	lastLogOptions *search.SearchLogsOptions

	traces           []store.TraceSummary
	lastTraceOptions *search.ListTracesOptions

	// spans are the traces get_trace finds, by trace ID, sorted by start time.
	spans map[string][]store.Span
	// traceErr, when set, is what every Trace call returns.
	traceErr       error
	lastTraceExits []search.ProcessExit

	metrics []store.MetricInfo
	// metricData are the metrics get_metric finds, by metricKey.
	metricData        map[string]search.MetricData
	metricErr         error
	lastMetricOptions *search.MetricDataOptions
}

// metricKey is how fakeTelemetrySearcher.metricData is keyed: "gateway requests".
func metricKey(service, name string) string { return service + " " + name }

func (f *fakeTelemetrySearcher) SearchLogs(options search.SearchLogsOptions) ([]models.Logline, int, error) {
	f.lastLogOptions = &options
	if f.err != nil {
		return nil, 0, f.err
	}
	logs := f.logs
	if options.Limit > 0 && len(logs) > options.Limit {
		logs = logs[:options.Limit]
	}
	return slices.Clone(logs), len(f.logs), nil
}

// ListTraces marks the traces that the exits in options interrupted, as the search engine does
// (with the same search.Interruptions), so tests see which exits the tool passed.
func (f *fakeTelemetrySearcher) ListTraces(options search.ListTracesOptions) ([]search.TraceEntry, int) {
	f.lastTraceOptions = &options
	summaries := f.traces
	if options.Limit > 0 && len(summaries) > options.Limit {
		summaries = summaries[:options.Limit]
	}
	traces := make([]search.TraceEntry, len(summaries))
	for i, summary := range summaries {
		traces[i] = search.TraceEntry{TraceSummary: summary, Interruptions: search.Interruptions(summary, options.Exits)}
	}
	return traces, len(f.traces)
}

// Trace returns the spans of a trace and marks the exits that interrupted it, as the search engine
// does (with the same search.Interruptions).
func (f *fakeTelemetrySearcher) Trace(traceID string, exits []search.ProcessExit) ([]store.Span, []search.ProcessExit, error) {
	f.lastTraceExits = exits
	if f.traceErr != nil {
		return nil, nil, f.traceErr
	}
	spans, ok := f.spans[traceID]
	if !ok {
		return nil, nil, search.ErrTraceNotFound
	}
	summary := store.TraceSummary{TraceID: traceID, RootMissing: true, Start: spans[0].Start, End: spans[0].End}
	services := map[string]bool{}
	for _, span := range spans {
		summary.Start = minTime(summary.Start, span.Start)
		if span.End.After(summary.End) {
			summary.End = span.End
		}
		summary.RootMissing = summary.RootMissing && span.ParentSpanID != ""
		services[span.Service] = true
	}
	summary.Services = slices.Sorted(maps.Keys(services))
	return slices.Clone(spans), search.Interruptions(summary, exits), nil
}

func (f *fakeTelemetrySearcher) ListMetrics(search.ListMetricsOptions) []store.MetricInfo {
	return slices.Clone(f.metrics)
}

// MetricData keeps the points from options.From on, and only the series with points left, as the
// search engine does.
func (f *fakeTelemetrySearcher) MetricData(options search.MetricDataOptions) (search.MetricData, error) {
	f.lastMetricOptions = &options
	if f.metricErr != nil {
		return search.MetricData{}, f.metricErr
	}
	data, ok := f.metricData[metricKey(options.Service, options.Name)]
	if !ok {
		return search.MetricData{}, search.ErrMetricNotFound
	}
	result := search.MetricData{Metric: data.Metric}
	for _, series := range data.Series {
		points := slices.DeleteFunc(slices.Clone(series.Points), func(point search.PointData) bool {
			return point.Time.Before(options.From)
		})
		if len(points) > 0 {
			result.Series = append(result.Series, search.SeriesData{Attributes: series.Attributes, Points: points})
		}
	}
	return result, nil
}

// newTestServer returns a server whose searches find nothing; newSearchTestServer sets what they find.
func newTestServer(reporter ProjectReporter) *Server {
	return newSearchTestServer(reporter, &fakeTelemetrySearcher{})
}

func newSearchTestServer(reporter ProjectReporter, searcher TelemetrySearcher) *Server {
	server := New("test", reporter, searcher)
	server.now = func() time.Time { return statusNow }
	return server
}

// connectTestClient connects an MCP client to server in memory, so a test calls the tools the way
// an agent does: arguments go through the SDK's schema validation, errors become tool errors.
func connectTestClient(t *testing.T, server *Server) *mcpsdk.ClientSession {
	t.Helper()
	ctx := context.Background()

	serverTransport, clientTransport := mcpsdk.NewInMemoryTransports()
	serverSession, err := server.mcpServer.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = serverSession.Close() })

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test-client", Version: "test"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// resultText returns the text of a tool result, without the spaces tabwriter leaves at the end of
// lines whose last cells are empty.
func resultText(t *testing.T, result *mcpsdk.CallToolResult) string {
	t.Helper()
	require.NotNil(t, result)
	require.Len(t, result.Content, 1, "the result should be one text block")
	text, ok := result.Content[0].(*mcpsdk.TextContent)
	require.True(t, ok, "the result should be text, got %T", result.Content[0])

	lines := strings.Split(text.Text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n")
}
