package mcp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/localdev-build/localdev/internal/search"
	"github.com/localdev-build/localdev/internal/store"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// What get_trace shows of a large trace. A trace with thousands of spans (a loop of queries) would
// fill the context: runs of the same operation are folded into one line first, then the tree is cut.
const (
	maxTraceSpanLines = 300
	// minFoldedSpans is the shortest run of sibling spans with the same operation that is folded
	// into one line ("×12"), which is also how an N+1 query pattern stands out.
	minFoldedSpans = 3
	// maxAttributeValueRunes cuts long attribute values, such as SQL statements or payloads.
	maxAttributeValueRunes = 300
	maxStacktraceLines     = 30
)

// traceIDPattern is a trace ID as OpenTelemetry writes it: 16 bytes in hex.
var traceIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

// getTraceInput holds the arguments of get_trace.
type getTraceInput struct {
	TraceID    string `json:"trace_id" jsonschema:"the trace ID (32 hexadecimal characters), as search_traces and search_logs show it"`
	Attributes bool   `json:"attributes,omitempty" jsonschema:"also show the attributes and events of spans that didn't fail (default: only of failed spans)"`
}

func getTraceTool() *mcpsdk.Tool {
	return &mcpsdk.Tool{
		Name:        "get_trace",
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		Description: "Shows one trace as a tree of spans: which service did what, when, for how long, and which spans failed," +
			" with their error messages, attributes and exceptions (stack traces). Use it on a trace_id from search_traces or" +
			" search_logs to see where a request failed or spent its time.",
	}
}

func (s *Server) getTrace(ctx context.Context, req *mcpsdk.CallToolRequest, input getTraceInput) (*mcpsdk.CallToolResult, any, error) {
	if !traceIDPattern.MatchString(input.TraceID) {
		return nil, nil, fmt.Errorf("invalid trace_id %q: a trace ID is 32 hexadecimal characters, as search_traces and search_logs show it", input.TraceID)
	}
	traceID := strings.ToLower(input.TraceID)

	exits := search.ProcessExits(s.projectReporter.ServiceStatuses(), s.projectReporter.PastServiceRuns())
	spans, interruptions, err := s.telemetrySearcher.Trace(traceID, exits)
	if errors.Is(err, search.ErrTraceNotFound) || (err == nil && len(spans) == 0) {
		return nil, nil, fmt.Errorf("trace %s not found: it hasn't arrived yet (spans arrive up to ~10 s after a request),"+
			" or it was dropped to make room for newer ones", traceID)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("could not get trace %s: %w", traceID, err)
	}
	return textResult(formatTrace(traceID, spans, interruptions, input.Attributes, s.now())), nil, nil
}

// traceRow is one line of the span tree: a span, or a run of spans folded into one line.
type traceRow struct {
	start, took string
	// text is the indented operation; details are the lines under it (attributes, exceptions).
	text    string
	depth   int
	details []string
}

// formatTrace writes a summary of the trace, then its spans as a tree, children indented under
// their parent and in the order they started:
//
//	start   took   span
//	+0s     632ms  gateway POST /orders (server)
//	+1.2ms  600ms    worker reconcile order  ERROR: assignment to entry in nil map
//	                   exception: runtime.Error: assignment to entry in nil map
//
// spans are sorted by start time, as the search engine returns them.
func formatTrace(traceID string, spans []store.Span, interruptions []search.ProcessExit, allDetails bool, now time.Time) string {
	traceStart, traceEnd := spans[0].Start, spans[0].End
	received := make(map[string]bool, len(spans))
	services := map[string]bool{}
	failed, rootMissing := 0, true
	for _, span := range spans {
		traceStart = minTime(traceStart, span.Start)
		if span.End.After(traceEnd) {
			traceEnd = span.End
		}
		received[span.SpanID] = true
		services[span.Service] = true
		if span.Status == store.ErrorSpanStatus {
			failed++
		}
		if span.ParentSpanID == "" {
			rootMissing = false
		}
	}

	var text strings.Builder
	fmt.Fprintf(&text, "now: %s\n", now.Local().Format("15:04:05 MST"))
	fmt.Fprintf(&text, "trace %s: started %s, took %s, %s", traceID, logTime(traceStart, now), traceDuration(traceEnd.Sub(traceStart)), countOf(len(spans), "span"))
	if failed > 0 {
		fmt.Fprintf(&text, " (%d failed)", failed)
	}
	fmt.Fprintf(&text, ", services: %s\n", strings.Join(slices.Sorted(maps.Keys(services)), ", "))
	if len(interruptions) > 0 {
		fmt.Fprintf(&text, "cut short: %s\n", formatInterruptions(interruptions, now))
	}
	if rootMissing {
		text.WriteString("root span missing: the first span of the request hasn't arrived, because it's still running or" +
			" its service stopped before sending it. Spans whose parent hasn't arrived are at the top level.\n")
	}

	// A span whose parent hasn't arrived is shown at the top level, so no span is lost.
	children := map[string][]*store.Span{}
	var roots []*store.Span
	for i := range spans {
		span := &spans[i]
		if span.ParentSpanID == "" || !received[span.ParentSpanID] || span.ParentSpanID == span.SpanID {
			roots = append(roots, span)
		} else {
			children[span.ParentSpanID] = append(children[span.ParentSpanID], span)
		}
	}

	tree := spanTree{
		traceStart: traceStart,
		children:   children,
		received:   received,
		allDetails: allDetails,
		shown:      map[*store.Span]bool{},
	}
	tree.add(roots, 0)

	// Failed spans the cut left out are listed after the tree: they're what the agent came for.
	var leftOut []*store.Span
	for i := range spans {
		if span := &spans[i]; !tree.shown[span] && span.Status == store.ErrorSpanStatus {
			leftOut = append(leftOut, span)
		}
	}

	rows := tree.rows
	if len(leftOut) > 0 {
		rows = append(rows, traceRow{text: "failed spans not shown above:"})
		for _, span := range leftOut {
			rows = append(rows, tree.spanRow(span, 1))
		}
	}
	writeTraceRows(&text, rows)

	if notShown := len(spans) - len(tree.shown); notShown > 0 {
		fmt.Fprintf(&text, "%s not shown: the tree is cut after %d lines.\n", countOf(notShown, "more span"), maxTraceSpanLines)
	}
	return text.String()
}

// spanTree collects the rows of the tree, depth first.
type spanTree struct {
	traceStart time.Time
	children   map[string][]*store.Span
	received   map[string]bool
	allDetails bool

	rows  []traceRow
	shown map[*store.Span]bool
}

// add adds siblings and their descendants at depth, folding runs of the same operation.
func (t *spanTree) add(siblings []*store.Span, depth int) {
	for i := 0; i < len(siblings); {
		if len(t.rows) >= maxTraceSpanLines {
			return
		}
		span := siblings[i]
		if t.shown[span] { // a cycle of parent IDs
			i++
			continue
		}

		run := 1
		for t.foldable(span) && i+run < len(siblings) && t.foldable(siblings[i+run]) && sameOperation(span, siblings[i+run]) {
			run++
		}
		if run >= minFoldedSpans {
			t.rows = append(t.rows, t.foldedRow(siblings[i:i+run], depth))
			i += run
			continue
		}

		t.rows = append(t.rows, t.spanRow(span, depth))
		t.add(t.children[span.SpanID], depth+1)
		i++
	}
}

// foldable reports whether a span can be folded with its siblings: nothing under it, and nothing
// about it that the folded line would hide.
func (t *spanTree) foldable(span *store.Span) bool {
	return !t.allDetails && len(t.children[span.SpanID]) == 0 && span.Status != store.ErrorSpanStatus &&
		!slices.ContainsFunc(span.Events, isException)
}

func sameOperation(a, b *store.Span) bool {
	return a.Service == b.Service && a.Name == b.Name && a.Kind == b.Kind
}

// spanRow is the line of one span, with its details when it failed or they were asked for.
func (t *spanTree) spanRow(span *store.Span, depth int) traceRow {
	t.shown[span] = true
	row := traceRow{start: "+" + traceDuration(span.Start.Sub(t.traceStart)), took: traceDuration(span.End.Sub(span.Start)), depth: depth}

	row.text = operation(span)
	if span.ParentSpanID != "" && !t.received[span.ParentSpanID] {
		row.text += " (parent span missing)"
	}
	if span.Status == store.ErrorSpanStatus {
		row.text += "  ERROR"
		if span.StatusMessage != "" {
			row.text += ": " + shortenText(firstLine(span.StatusMessage), maxAttributeValueRunes)
		}
	}

	showAll := t.allDetails || span.Status == store.ErrorSpanStatus
	if showAll && len(span.Attributes) > 0 {
		row.details = append(row.details, "attributes: "+formatAttributes(span.Attributes))
	}
	for _, event := range span.Events {
		if isException(event) {
			row.details = append(row.details, t.exceptionLines(event)...)
		} else if showAll {
			line := fmt.Sprintf("event %s at +%s", event.Name, traceDuration(event.Time.Sub(t.traceStart)))
			if len(event.Attributes) > 0 {
				line += ": " + formatAttributes(event.Attributes)
			}
			row.details = append(row.details, line)
		}
	}
	return row
}

// foldedRow is one line for a run of spans with the same operation: when the first started, how
// long the run took, and how long each took.
func (t *spanTree) foldedRow(run []*store.Span, depth int) traceRow {
	first, end := run[0], run[0].End
	shortest, longest := first.End.Sub(first.Start), first.End.Sub(first.Start)
	for _, span := range run {
		t.shown[span] = true
		if span.End.After(end) {
			end = span.End
		}
		took := span.End.Sub(span.Start)
		shortest, longest = min(shortest, took), max(longest, took)
	}
	each := traceDuration(shortest)
	if longest != shortest {
		each += " to " + traceDuration(longest)
	}
	return traceRow{
		start: "+" + traceDuration(first.Start.Sub(t.traceStart)),
		took:  traceDuration(end.Sub(first.Start)),
		text:  fmt.Sprintf("%s ×%d, each %s", operation(first), len(run), each),
		depth: depth,
	}
}

// exceptionLines describe an exception event: its type and message, then its stack trace.
func (t *spanTree) exceptionLines(event store.SpanEvent) []string {
	var typeAndMessage []string
	for _, key := range []string{"exception.type", "exception.message"} {
		if value, ok := event.Attributes[key]; ok {
			typeAndMessage = append(typeAndMessage, shortenText(firstLine(fmt.Sprint(value)), maxAttributeValueRunes))
		}
	}
	lines := []string{fmt.Sprintf("exception at +%s: %s", traceDuration(event.Time.Sub(t.traceStart)), strings.Join(typeAndMessage, ": "))}

	stacktrace, _ := event.Attributes["exception.stacktrace"].(string)
	if stacktrace = strings.TrimSpace(stacktrace); stacktrace != "" {
		stackLines := strings.Split(stacktrace, "\n")
		for _, stackLine := range stackLines[:min(len(stackLines), maxStacktraceLines)] {
			lines = append(lines, "  "+strings.TrimRight(stackLine, "\r"))
		}
		if len(stackLines) > maxStacktraceLines {
			lines = append(lines, fmt.Sprintf("  … %s of the stack trace not shown", countOf(len(stackLines)-maxStacktraceLines, "more line")))
		}
	}
	return lines
}

func isException(event store.SpanEvent) bool { return event.Name == "exception" }

// operation names what a span did: "gateway POST /orders (server)". Internal and unspecified
// kinds are left out; they're most spans, and say little.
func operation(span *store.Span) string {
	text := span.Service + " " + span.Name
	if span.Kind != store.InternalSpanKind && span.Kind != store.UnspecifiedSpanKind {
		text += " (" + span.Kind.String() + ")"
	}
	return text
}

// writeTraceRows pads start and took into columns, and indents each row's text by its depth;
// its details go under the text, two spaces further in.
func writeTraceRows(text *strings.Builder, rows []traceRow) {
	// Widths are in characters, not bytes: µs is one character, two bytes.
	startWidth, tookWidth := len("start"), len("took")
	for _, row := range rows {
		startWidth = max(startWidth, utf8.RuneCountInString(row.start))
		tookWidth = max(tookWidth, utf8.RuneCountInString(row.took))
	}
	pad := func(cell string, width int) string {
		return cell + strings.Repeat(" ", width-utf8.RuneCountInString(cell)+2)
	}
	fmt.Fprintf(text, "%s%sspan\n", pad("start", startWidth), pad("took", tookWidth))
	for _, row := range rows {
		indent := strings.Repeat("  ", row.depth)
		fmt.Fprintf(text, "%s%s%s%s\n", pad(row.start, startWidth), pad(row.took, tookWidth), indent, row.text)
		detailIndent := strings.Repeat(" ", startWidth+2+tookWidth+2) + indent + "  "
		for _, detail := range row.details {
			fmt.Fprintf(text, "%s%s\n", detailIndent, detail)
		}
	}
}

// formatAttributes writes attributes sorted by key: `http.route="/orders", http.status_code=500`.
// Strings are quoted, so an empty or spaced value can't be misread; long values are cut.
func formatAttributes(attributes map[string]any) string {
	parts := make([]string, 0, len(attributes))
	for _, key := range slices.Sorted(maps.Keys(attributes)) {
		var value string
		if text, ok := attributes[key].(string); ok {
			value = strconv.Quote(shortenText(text, maxAttributeValueRunes))
		} else {
			value = shortenText(fmt.Sprint(attributes[key]), maxAttributeValueRunes)
		}
		parts = append(parts, key+"="+value)
	}
	return strings.Join(parts, ", ")
}

// firstLine returns text up to its first line break.
func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimRight(line, "\r")
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
