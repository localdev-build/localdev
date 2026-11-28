// Package mcp wraps around the "official" MCP SDK for Go.
// It also creates a default MCP server with the default options
// (stateless, JSON response).
package mcp

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/localdev-build/localdev/internal/models"
	"github.com/localdev-build/localdev/internal/project"
	"github.com/localdev-build/localdev/internal/search"
	"github.com/localdev-build/localdev/internal/store"
	"github.com/localdev-build/localdev/internal/timeparse"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// terminalEscapes matches the escape sequences services write for a terminal: colours and cursor
// movement (CSI, "ESC [... m"), window titles and hyperlinks (OSC, "ESC ] ... BEL"), and the short
// two-byte ones. The UI strips the same (frontend/src/components/service-output.tsx).
var terminalEscapes = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-Z\\-_]`)

// How many lines service_output returns: enough for a stack trace by default, and at most what
// still fits comfortably in a model's context (lines are up to 4 KiB each).
const (
	defaultServiceOutputLines = 50
	maxServiceOutputLines     = 500
)

// serviceOutputInput holds the arguments of service_output; the SDK builds the tool's input schema
// from it, and the jsonschema tags are the descriptions the model reads.
type serviceOutputInput struct {
	Service string `json:"service" jsonschema:"the service name, as project_status lists it"`
	Stream  string `json:"stream,omitempty" jsonschema:"stderr (the default) or stdout"`
	Tail    int    `json:"tail,omitempty" jsonschema:"how many of the last lines to return (default 50, at most 500)"`
}

// ProjectReporter is the minimal interface exposed via the MCP protocol.
type ProjectReporter interface {
	ServiceStatuses() map[string]project.BinaryStatus
	CollectorStatus() project.BinaryStatus
	ServiceOutput(name string, stream project.OutputStream, maxLines int) (project.ServiceOutput, error)
	StartedAt() time.Time
	PastServiceRuns() map[string][]project.BinaryStatus
}

// TelemetrySearcher finds the logs, traces and metrics the collector received (*search.Engine).
type TelemetrySearcher interface {
	SearchLogs(search.SearchLogsOptions) ([]models.Logline, int, error)
	ListTraces(search.ListTracesOptions) ([]search.TraceEntry, int)
	Trace(traceID string, exits []search.ProcessExit) ([]store.Span, []search.ProcessExit, error)
	ListMetrics(search.ListMetricsOptions) []store.MetricInfo
	MetricData(search.MetricDataOptions) (search.MetricData, error)
}

// How many logs search_logs returns: enough to see what led up to an error by default, and at most
// what still fits comfortably in a model's context.
const (
	defaultSearchLogsLimit = 50
	maxSearchLogsLimit     = 200
	// maxLogMessageRunes cuts long messages, such as logged JSON payloads, which would fill the context.
	maxLogMessageRunes = 1000
)

// searchLogsInput holds the arguments of search_logs. Every argument is optional: none returns the
// newest logs.
type searchLogsInput struct {
	Query    string   `json:"query,omitempty" jsonschema:"text to find in the message or in an attribute value, case-insensitive"`
	Services []string `json:"services,omitempty" jsonschema:"only logs from these services"`
	Level    string   `json:"level,omitempty" jsonschema:"the lowest level to include: trace, debug, info, warn, error or fatal; error means error and fatal"`
	TraceID  string   `json:"trace_id,omitempty" jsonschema:"only logs written inside this trace"`
	Since    string   `json:"since,omitempty" jsonschema:"how far back to look: a duration like 15m, 2h or 1d, or an RFC 3339 time (default: all logs ldev has)"`
	Limit    int      `json:"limit,omitempty" jsonschema:"at most this many logs (default 50, at most 200)"`
}

// How many traces search_traces returns. A trace is a longer line than a log, so fewer than
// search_logs.
const (
	defaultSearchTracesLimit = 20
	maxSearchTracesLimit     = 100
)

// searchTracesInput holds the arguments of search_traces. Every argument is optional: none returns the
// newest traces.
type searchTracesInput struct {
	Status      string   `json:"status,omitempty" jsonschema:"error: traces with a failed span, or cut short when a service stopped; ok: complete traces without errors (default: both)"`
	Services    []string `json:"services,omitempty" jsonschema:"only traces with a span from one of these services"`
	MinDuration string   `json:"min_duration,omitempty" jsonschema:"only traces that took at least this long, like 500ms or 2s"`
	Query       string   `json:"query,omitempty" jsonschema:"the start of a trace ID, or part of the root operation (GET /orders) or of a service name"`
	Since       string   `json:"since,omitempty" jsonschema:"how far back to look: a duration like 15m, 2h or 1d, or an RFC 3339 time (default: all traces ldev has)"`
	Limit       int      `json:"limit,omitempty" jsonschema:"at most this many traces (default 20, at most 100)"`
}

// Server is responsible for handling the MCP queries from the agents.
type Server struct {
	mcpServer         *mcpsdk.Server
	mcpServerHandler  *mcpsdk.StreamableHTTPHandler
	projectReporter   ProjectReporter
	telemetrySearcher TelemetrySearcher
	now               func() time.Time
}

// New returns a new instance of a Server (which is a wrapper around MCP Server)
// with the default configuration.
func New(version string, reporter ProjectReporter, telemetry TelemetrySearcher) *Server {
	options := &mcpsdk.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
	}

	serverImplementation := &mcpsdk.Implementation{
		Name:    "localdev",
		Title:   "Localdev MCP Server",
		Version: version,
	}

	server := mcpsdk.NewServer(serverImplementation, nil)
	handler := mcpsdk.NewStreamableHTTPHandler(
		func(r *http.Request) *mcpsdk.Server { return server },
		options)

	s := &Server{
		mcpServer:         server,
		mcpServerHandler:  handler,
		projectReporter:   reporter,
		telemetrySearcher: telemetry,
		now:               func() time.Time { return time.Now() },
	}

	projectStatus := &mcpsdk.Tool{
		Name:        "project_status",
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		Description: `Start here: shows which services are running, stopped, crashed, or failed, with PIDs, start and stop times and why a service stopped`,
	}

	serviceOutput := &mcpsdk.Tool{
		Name:        "service_output",
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		Description: "The last lines a service wrote to stderr (the default) or stdout. Use it after project_status shows a crashed or failed service:" +
			" panics, stack traces and error messages end up here. Also for services that log to stdout instead of sending OpenTelemetry logs.",
	}

	logSearch := &mcpsdk.Tool{
		Name:        "search_logs",
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		Description: "Searches the logs that services sent over OpenTelemetry. Use it to find errors (level \"error\")," +
			" what happened around a failure (since \"5m\"), or everything logged in one request (trace_id from search_traces)." +
			" When you know which service is involved, filter by it with services: the results are shorter and more relevant." +
			" Logs arrive up to ~10 s after they're written; if something you expect is missing, wait and search again.",
	}

	traceSearch := &mcpsdk.Tool{
		Name:        "search_traces",
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		Description: "Lists recent requests and jobs (traces): when they started, how long they took, whether they failed." +
			" Use status \"error\" to find failed requests, including those cut short when a service crashed, then get_trace with a trace_id to see where." +
			" When you know which service is involved, filter by it with services: the results are shorter and more relevant." +
			" Spans arrive up to ~10 s after a request; if a trace you expect is missing, wait and search again.",
	}

	listMetricsTool := &mcpsdk.Tool{
		Name:        "list_metrics",
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		Description: "Lists the metrics that services sent over OpenTelemetry: name, type, unit, how many series, which" +
			" attributes split them into series, and when the last point arrived. Use it to find the service and name" +
			" for get_metric. When you know which service is involved, filter by it with service. Most SDKs send metrics" +
			" once a minute, so a new metric can take that long to appear.",
	}

	getMetricTool := &mcpsdk.Tool{
		Name:        "get_metric",
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		Description: "Summarizes one metric over time, per series (one series per combination of attribute values):" +
			" gauges with their latest, min, average and max; counters with how much they grew and their rate per second;" +
			" histograms (like request durations) with count, average and p50, p95 and p99. Use list_metrics first for" +
			" the service and name.",
	}

	getTraceTool := &mcpsdk.Tool{
		Name:        "get_trace",
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		Description: "Shows one trace as a tree of spans: which service did what, when, for how long, and which spans failed," +
			" with their error messages, attributes and exceptions (stack traces). Use it on a trace_id from search_traces or" +
			" search_logs to see where a request failed or spent its time.",
	}

	mcpsdk.AddTool(server, projectStatus, s.projectStatus)
	mcpsdk.AddTool(server, serviceOutput, s.serviceOutput)
	mcpsdk.AddTool(server, logSearch, s.searchLogs)
	mcpsdk.AddTool(server, traceSearch, s.searchTraces)
	mcpsdk.AddTool(server, getTraceTool, s.getTrace)
	mcpsdk.AddTool(server, listMetricsTool, s.listMetrics)
	mcpsdk.AddTool(server, getMetricTool, s.getMetric)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	s.mcpServerHandler.ServeHTTP(w, req)
}

func (s *Server) projectStatus(ctx context.Context, req *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, any, error) {
	serviceStatuses := s.projectReporter.ServiceStatuses()
	collectorStatus := s.projectReporter.CollectorStatus()
	startedAt := s.projectReporter.StartedAt()
	now := s.now()

	sortedServiceNames := slices.Sorted(maps.Keys(serviceStatuses))
	totalCount := len(serviceStatuses)
	var runningCount, failedCount, crashedCount, stoppedCount = 0, 0, 0, 0
	for _, state := range serviceStatuses {
		switch state.State {
		case project.RunningState:
			runningCount += 1
		case project.FailedState:
			failedCount += 1
		case project.CrashedState:
			crashedCount += 1
		case project.StoppedState:
			stoppedCount += 1
		}
	}

	buf := bytes.NewBuffer([]byte{})
	writer := tabwriter.NewWriter(buf, 0, 0, 2, ' ', 0)

	fmt.Fprintf(writer, "now: %s\n", now.Local().Format("15:04:05 MST"))
	fmt.Fprintf(writer, "started at: %s (%s ago)\n", clockTime(startedAt, now), elapsedTime(startedAt, now))
	fmt.Fprintf(writer, "%s: %d running, %d failed, %d crashed, %d stopped\n", countOf(totalCount, "service"), runningCount, failedCount, crashedCount, stoppedCount)

	fmt.Fprintf(writer, "name\tstatus\tPID\tstarted at\tstopped at\tError\n")
	/*
		name	 status     PID     started at     stopped at      error
		a     running    XYZ      at
		b     stopped             at              at
		c     failed                              at
		d     crashed                             at            err
	*/
	writeStatusRow(writer, "collector", collectorStatus, now)
	for _, serviceName := range sortedServiceNames {
		serviceStatus := serviceStatuses[serviceName]
		writeStatusRow(writer, serviceName, serviceStatus, now)
	}

	writer.Flush()

	return textResult(string(buf.Bytes())), nil, nil
}

func (s *Server) serviceOutput(ctx context.Context, req *mcpsdk.CallToolRequest, input serviceOutputInput) (*mcpsdk.CallToolResult, any, error) {
	stream := project.OutputStream(input.Stream)
	if stream == "" {
		stream = project.Stderr
	}
	if stream != project.Stderr && stream != project.Stdout {
		return nil, nil, fmt.Errorf("invalid stream %q: use \"stderr\" or \"stdout\"", input.Stream)
	}

	if input.Tail < 0 {
		return nil, nil, fmt.Errorf("invalid tail %d: use a number of lines between 1 and %d", input.Tail, maxServiceOutputLines)
	}
	tail := defaultServiceOutputLines
	if input.Tail != 0 {
		tail = min(input.Tail, maxServiceOutputLines)
	}

	output, err := s.projectReporter.ServiceOutput(input.Service, stream, tail)
	if errors.Is(err, project.ErrUnknownService) {
		services := slices.Sorted(maps.Keys(s.projectReporter.ServiceStatuses()))
		return nil, nil, fmt.Errorf("no service named %q; services are: %s", input.Service, strings.Join(services, ", "))
	}
	if err != nil {
		return nil, nil, fmt.Errorf("could not read the %s of %s: %w", stream, input.Service, err)
	}

	status := s.projectReporter.ServiceStatuses()[input.Service]
	return textResult(formatServiceOutput(output, status)), nil, nil
}

func (s *Server) searchLogs(ctx context.Context, req *mcpsdk.CallToolRequest, input searchLogsInput) (*mcpsdk.CallToolResult, any, error) {
	now := s.now()

	// level is the lowest level to include, so "warn" keeps warn, error and fatal. No level keeps all.
	var levels []models.LogLevel
	if input.Level != "" {
		lowest, ok := models.ParseLogLevel(input.Level)
		if !ok {
			return nil, nil, fmt.Errorf("unknown level %q: use trace, debug, info, warn, error or fatal", input.Level)
		}
		for level := lowest; level <= models.Fatal; level++ {
			levels = append(levels, level)
		}
	}

	// timeparse's error already lists the forms it accepts, so the model can correct the call.
	from, err := timeparse.Parse(input.Since, now)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid since: %w", err)
	}

	if input.Limit < 0 {
		return nil, nil, fmt.Errorf("invalid limit %d: use a number of logs between 1 and %d", input.Limit, maxSearchLogsLimit)
	}
	limit := defaultSearchLogsLimit
	if input.Limit != 0 {
		limit = min(input.Limit, maxSearchLogsLimit)
	}

	logs, total, err := s.telemetrySearcher.SearchLogs(search.SearchLogsOptions{
		Services: input.Services,
		Levels:   levels,
		Query:    input.Query,
		TraceID:  input.TraceID,
		From:     from,
		Limit:    limit,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("could not search the logs: %w", err)
	}

	// Nothing matching is an answer, not a failed call.
	if total == 0 {
		return textResult(formatNoLogs(input, levels, from, now)), nil, nil
	}
	return textResult(formatLogs(logs, total, now)), nil, nil
}

func (s *Server) searchTraces(ctx context.Context, req *mcpsdk.CallToolRequest, input searchTracesInput) (*mcpsdk.CallToolResult, any, error) {
	now := s.now()

	var status search.TraceStatusFilter
	switch input.Status {
	case "":
		status = search.AnyTraceStatus
	case "error":
		status = search.ErrorTraces
	case "ok":
		status = search.OKTraces
	default:
		return nil, nil, fmt.Errorf("invalid status %q: use \"error\" or \"ok\"", input.Status)
	}

	var minDuration time.Duration
	if input.MinDuration != "" {
		var err error
		minDuration, err = time.ParseDuration(input.MinDuration)
		if err != nil || minDuration < 0 {
			return nil, nil, fmt.Errorf("invalid min_duration %q: use a duration like 500ms or 2s", input.MinDuration)
		}
	}

	// timeparse's error already lists the forms it accepts, so the model can correct the call.
	from, err := timeparse.Parse(input.Since, now)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid since: %w", err)
	}

	if input.Limit < 0 {
		return nil, nil, fmt.Errorf("invalid limit %d: use a number of traces between 1 and %d", input.Limit, maxSearchTracesLimit)
	}
	limit := defaultSearchTracesLimit
	if input.Limit != 0 {
		limit = min(input.Limit, maxSearchTracesLimit)
	}

	traces, total := s.telemetrySearcher.ListTraces(search.ListTracesOptions{
		From:        from,
		Services:    input.Services,
		Status:      status,
		MinDuration: minDuration,
		Query:       input.Query,
		Limit:       limit,
		// With the services that stopped, a request that died with its process shows as
		// interrupted (and failed), rather than only incomplete.
		Exits: search.ProcessExits(s.projectReporter.ServiceStatuses(), s.projectReporter.PastServiceRuns()),
	})

	// Nothing matching is an answer, not a failed call.
	if total == 0 {
		return textResult(formatNoTraces(input, from, now)), nil, nil
	}
	return textResult(formatTraces(traces, total, now)), nil, nil
}

// formatTraces writes the current time, a header that says which traces these are, then a table
// with one trace per row, oldest first like search_logs:
//
//	started       took   status       spans        root                 services         trace_id
//	15:10:01.280  738ms  interrupted  6, 2 failed  gateway POST /orders  gateway, worker  4bf9…  cut short: worker crashed at 15:10:02 (exit status 2)
//
// A note below the table explains a root span that's missing.
func formatTraces(traces []search.TraceEntry, total int, now time.Time) string {
	var text strings.Builder
	fmt.Fprintf(&text, "now: %s\n", now.Local().Format("15:04:05 MST"))
	if total > len(traces) {
		fmt.Fprintf(&text, "the newest %d of %d matching traces, oldest first (narrow with status, services, min_duration, query or since):\n", len(traces), total)
	} else {
		fmt.Fprintf(&text, "%s, oldest first:\n", countOf(len(traces), "matching trace"))
	}

	// Trace IDs all have 32 characters, so the interruptions after them line up too, although
	// tabwriter doesn't align text after a row's last tab.
	writer := tabwriter.NewWriter(&text, 0, 0, 2, ' ', 0)
	fmt.Fprint(writer, "started\ttook\tstatus\tspans\troot\tservices\ttrace_id\n")
	rootMissing := false
	// ListTraces returns the newest first.
	for i := len(traces) - 1; i >= 0; i-- {
		trace := traces[i]
		root := trace.Root.Service + " " + trace.Root.Name
		if trace.RootMissing {
			root += " (root span missing)"
			rootMissing = true
		}
		spans := strconv.Itoa(trace.SpanCount)
		if trace.ErrorCount > 0 {
			spans += fmt.Sprintf(", %d failed", trace.ErrorCount)
		}
		fmt.Fprintf(writer, "%s\t%s\t%s\t%s\t%s\t%s\t%s", logTime(trace.Start, now), traceDuration(trace.End.Sub(trace.Start)),
			traceStatus(trace), spans, root, strings.Join(trace.Services, ", "), trace.TraceID)
		if len(trace.Interruptions) > 0 {
			fmt.Fprintf(writer, "\tcut short: %s", formatInterruptions(trace.Interruptions, now))
		}
		fmt.Fprintln(writer)
	}
	writer.Flush()

	if rootMissing {
		text.WriteString("root span missing: the first span of the request hasn't arrived, because it's still running or" +
			" its service stopped before sending it; root shows the earliest span that did arrive.\n")
	}
	return text.String()
}

// traceStatus is the outcome of a trace, worst first: cut short by a service that stopped, with a
// failed span, still without its root span, or ok.
func traceStatus(trace search.TraceEntry) string {
	switch {
	case len(trace.Interruptions) > 0:
		return "interrupted"
	case trace.ErrorCount > 0:
		return "error"
	case trace.RootMissing:
		return "incomplete"
	default:
		return "ok"
	}
}

// traceDuration rounds a duration to about three digits: "740µs", "1.4ms", "738ms", "1.24s".
func traceDuration(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return d.Round(time.Microsecond).String()
	case d < 10*time.Millisecond:
		return d.Round(100 * time.Microsecond).String()
	case d < time.Second:
		return d.Round(time.Millisecond).String()
	default:
		return d.Round(10 * time.Millisecond).String()
	}
}

// formatInterruptions describes the exits that probably cut a trace short, in the order they
// happened: "worker crashed at 15:10:02 (exit status 2)".
func formatInterruptions(exits []search.ProcessExit, now time.Time) string {
	exits = slices.Clone(exits)
	slices.SortFunc(exits, func(a, b search.ProcessExit) int {
		return cmp.Or(a.At.Compare(b.At), strings.Compare(a.Service, b.Service))
	})
	descriptions := make([]string, len(exits))
	for i, exit := range exits {
		ended := "stopped"
		if exit.Crashed {
			ended = "crashed"
		}
		descriptions[i] = fmt.Sprintf("%s %s at %s (%s)", exit.Service, ended, clockTime(exit.At, now), exit.Reason)
	}
	return strings.Join(descriptions, "; ")
}

// formatNoTraces says which filters matched nothing and what to try next, like formatNoLogs.
func formatNoTraces(input searchTracesInput, from, now time.Time) string {
	var filters []string
	if input.Status != "" {
		filters = append(filters, "status "+input.Status)
	}
	if len(input.Services) > 0 {
		filters = append(filters, "services "+strings.Join(input.Services, ", "))
	}
	if input.MinDuration != "" {
		filters = append(filters, "min_duration "+input.MinDuration)
	}
	if input.Query != "" {
		filters = append(filters, fmt.Sprintf("query %q", input.Query))
	}
	if input.Since != "" {
		filters = append(filters, fmt.Sprintf("since %s (%s)", input.Since, clockTime(from, now)))
	}

	var text strings.Builder
	if len(filters) == 0 {
		text.WriteString("ldev has received no traces yet.\n")
	} else {
		fmt.Fprintf(&text, "No traces match: %s. Fewer filters or a longer since find more.\n", strings.Join(filters, "; "))
	}
	if len(filters) == 0 || len(input.Services) > 0 {
		text.WriteString("A service has traces here only if it sends spans over OpenTelemetry, under its service.name" +
			" (ldev sets it to the Projectfile name, but a service can change it).\n")
	}
	text.WriteString("Spans arrive up to ~10 s after a request: if you expect a trace, search again shortly.\n")
	return text.String()
}

// formatLogs writes the current time, a header that says which logs these are, then one entry per
// log, oldest first so they read like a log file:
//
//	15:10:02.017  error  worker   could not connect to postgres  trace_id=4bf92f3577b34da6a3ce929d0e0e4736
//
// A message longer than one line continues on indented lines, so every log stays one entry.
func formatLogs(logs []models.Logline, total int, now time.Time) string {
	var text strings.Builder
	fmt.Fprintf(&text, "now: %s\n", now.Local().Format("15:04:05 MST"))
	if total > len(logs) {
		fmt.Fprintf(&text, "the newest %d of %d matching logs, oldest first (narrow with level, services, query or since):\n", len(logs), total)
	} else {
		fmt.Fprintf(&text, "%s, oldest first:\n", countOf(len(logs), "matching log"))
	}

	// Columns are padded by hand rather than with tabwriter: the indented lines of multi-line
	// messages would split tabwriter's columns into blocks of different widths.
	times := make([]string, len(logs))
	timeWidth, levelWidth, serviceWidth := 0, 0, 0
	for i, logline := range logs {
		times[i] = logTime(logline.Timestamp, now)
		timeWidth = max(timeWidth, utf8.RuneCountInString(times[i]))
		levelWidth = max(levelWidth, utf8.RuneCountInString(logline.Level.String()))
		serviceWidth = max(serviceWidth, utf8.RuneCountInString(logline.Service))
	}

	// SearchLogs returns the newest first.
	for i := len(logs) - 1; i >= 0; i-- {
		logline := logs[i]
		messageLines := strings.Split(shortenMessage(cleanLogMessage(logline.Message)), "\n")

		fmt.Fprintf(&text, "%-*s  %-*s  %-*s  %s", timeWidth, times[i], levelWidth, logline.Level, serviceWidth, logline.Service, messageLines[0])
		if logline.TraceID != "" {
			fmt.Fprintf(&text, "  trace_id=%s", logline.TraceID)
		}
		text.WriteByte('\n')
		for _, line := range messageLines[1:] {
			text.WriteString("    ")
			text.WriteString(line)
			text.WriteByte('\n')
		}
	}
	return text.String()
}

// formatNoLogs says which filters matched nothing and what to try next; a model that only reads
// "nothing found" tends to conclude that nothing happened.
func formatNoLogs(input searchLogsInput, levels []models.LogLevel, from, now time.Time) string {
	var filters []string
	if input.Query != "" {
		filters = append(filters, fmt.Sprintf("query %q", input.Query))
	}
	if len(levels) > 0 {
		levelNames := make([]string, len(levels))
		for i, level := range levels {
			levelNames[i] = level.String()
		}
		filters = append(filters, "levels "+strings.Join(levelNames, ", "))
	}
	if len(input.Services) > 0 {
		filters = append(filters, "services "+strings.Join(input.Services, ", "))
	}
	if input.TraceID != "" {
		filters = append(filters, "trace_id "+input.TraceID)
	}
	if input.Since != "" {
		filters = append(filters, fmt.Sprintf("since %s (%s)", input.Since, clockTime(from, now)))
	}

	var text strings.Builder
	if len(filters) == 0 {
		text.WriteString("ldev has received no logs yet.\n")
	} else {
		fmt.Fprintf(&text, "No logs match: %s. Fewer filters or a longer since find more.\n", strings.Join(filters, "; "))
	}
	if len(filters) == 0 || len(input.Services) > 0 {
		text.WriteString("A service has logs here only if it sends them over OpenTelemetry, under its service.name" +
			" (ldev sets it to the Projectfile name, but a service can change it). service_output shows what a" +
			" service printed to stdout and stderr instead.\n")
	}
	text.WriteString("Logs arrive up to ~10 s after they're written: if you expect some, search again shortly.\n")
	return text.String()
}

// cleanLogMessage removes terminal escapes and progress-bar rewrites from every line of a message:
// services that colour their console output often send the same text as their log message.
func cleanLogMessage(message string) string {
	lines := strings.Split(strings.TrimRight(message, "\r\n"), "\n")
	for i, line := range lines {
		lines[i] = cleanTerminalLine(line)
	}
	return strings.Join(lines, "\n")
}

// shortenMessage cuts a message after maxLogMessageRunes characters and says how long it was.
func shortenMessage(message string) string {
	return shortenText(message, maxLogMessageRunes)
}

// shortenText cuts text after maxRunes characters and says how long it was.
func shortenText(text string, maxRunes int) string {
	runes := 0
	for i := range text {
		if runes == maxRunes {
			return fmt.Sprintf("%s… (cut, %d characters in all)", text[:i], utf8.RuneCountInString(text))
		}
		runes++
	}
	return text
}

// formatServiceOutput writes a header that says which lines these are and where the whole output
// is (an agent on this machine can read the file itself), then the lines without terminal escapes.
// A service that never started, and one that wrote nothing, get a sentence that says what to try.
func formatServiceOutput(output project.ServiceOutput, status project.BinaryStatus) string {
	// ldev creates the output files before it starts a service, so a service that failed to start
	// usually has a path, and empty files: its status says what went wrong.
	if status.State == project.FailedState {
		reason := "project_status shows why"
		if status.Err != nil {
			reason = status.Err.Error()
		}
		return fmt.Sprintf("%s never started, so it has no output: %s\n", output.Service, reason)
	}
	if output.Path == "" {
		return fmt.Sprintf("%s never started, so it has no output; project_status shows why.\n", output.Service)
	}
	if len(output.Lines) == 0 {
		otherStream := project.Stdout
		if output.Stream == project.Stdout {
			otherStream = project.Stderr
		}
		return fmt.Sprintf("%s has written nothing to %s (%s). Try stream %q.\n", output.Service, output.Stream, output.Path, otherStream)
	}

	var text strings.Builder
	if output.Truncated {
		fmt.Fprintf(&text, "%s %s, last %s (earlier lines not shown; the whole output is in %s):\n",
			output.Service, output.Stream, countOf(len(output.Lines), "line"), output.Path)
	} else {
		fmt.Fprintf(&text, "%s %s, %s, the whole output (from %s):\n", output.Service, output.Stream, countOf(len(output.Lines), "line"), output.Path)
	}
	for _, line := range output.Lines {
		text.WriteString(cleanTerminalLine(line))
		text.WriteByte('\n')
	}
	return text.String()
}

// countOf returns "1 line" or "N lines" for noun "line".
func countOf(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

// textResult wraps text as a tool result.
func textResult(text string) *mcpsdk.CallToolResult {
	return &mcpsdk.CallToolResult{Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: text}}}
}

func writeStatusRow(writer io.Writer, name string, status project.BinaryStatus, now time.Time) {
	var startedAt, stoppedAt, errorText = "", "", ""

	if !status.StartedAt.IsZero() {
		startedAt = fmt.Sprintf("%s (%s ago)", clockTime(status.StartedAt, now), elapsedTime(status.StartedAt, now))
	}

	if !status.StoppedAt.IsZero() {
		stoppedAt = fmt.Sprintf("%s (%s ago)", clockTime(status.StoppedAt, now), elapsedTime(status.StoppedAt, now))
	}

	if status.Err != nil {
		errorText = status.Err.Error()
	}

	pid := ""
	if status.PID != 0 {
		pid = strconv.FormatInt(int64(status.PID), 10)
	}

	fmt.Fprintf(writer, "%s\t%s\t%s\t%s\t%s\t%s\n", name, status.State.String(), pid, startedAt, stoppedAt, errorText)
}

// clockTime returns t as local clock time ("14:00:42"), with the date in front when t isn't on
// the same local day as now ("2026-11-26 23:59:59"), so a time from yesterday can't pass for today.
func clockTime(t, now time.Time) string {
	if sameLocalDay(t, now) {
		return t.Local().Format(time.TimeOnly)
	}
	return t.Local().Format(time.DateTime)
}

// logTime is clockTime with milliseconds ("15:10:02.017"): several logs often share a second, and
// their order matters.
func logTime(t, now time.Time) string {
	if sameLocalDay(t, now) {
		return t.Local().Format(time.TimeOnly + ".000")
	}
	return t.Local().Format(time.DateTime + ".000")
}

// sameLocalDay reports whether a and b fall on the same day in local time.
func sameLocalDay(a, b time.Time) bool {
	aYear, aMonth, aDay := a.Local().Date()
	bYear, bMonth, bDay := b.Local().Date()
	return aYear == bYear && aMonth == bMonth && aDay == bDay
}

// elapsedTime returns how long before now t was, rounded to the second ("3m12s", "1h12m33s")
func elapsedTime(t, now time.Time) string {
	return now.Sub(t).Round(time.Second).String()
}

// cleanTerminalLine returns a line as a terminal would have left it: only the text after the last
// carriage return (progress bars rewrite their line with \r), without colours and other escapes.
// Carriage returns at the end overwrite nothing, so they're dropped first: "done\r" stays "done".
func cleanTerminalLine(line string) string {
	line = strings.TrimRight(line, "\r")
	if cut := strings.LastIndexByte(line, '\r'); cut >= 0 {
		line = line[cut+1:]
	}
	return terminalEscapes.ReplaceAllString(line, "")
}
