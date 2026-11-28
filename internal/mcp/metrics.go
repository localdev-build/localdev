package mcp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/localdev-build/localdev/internal/search"
	"github.com/localdev-build/localdev/internal/store"
	"github.com/localdev-build/localdev/internal/timeparse"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// maxListedMetrics caps list_metrics: runtime instrumentation alone sends dozens per service.
	maxListedMetrics = 200
	// maxMetricSeries caps get_metric: a metric split by route and status can have hundreds of series.
	maxMetricSeries = 50
	// maxNamesInError caps the metric names and attribute values listed when nothing matches.
	maxNamesInError = 30
)

// metricsArriveNote says why a metric may be missing: OpenTelemetry SDKs export metrics every 60 s
// by default (OTEL_METRIC_EXPORT_INTERVAL), and ldev doesn't change that.
const metricsArriveNote = "A service has metrics here only if it sends them over OpenTelemetry; most SDKs send them once a" +
	" minute, so a new metric can take that long to arrive."

// listMetricsInput holds the arguments of list_metrics.
type listMetricsInput struct {
	Service string `json:"service,omitempty" jsonschema:"only the metrics of this service"`
	Query   string `json:"query,omitempty" jsonschema:"text to find in the metric name or description, case-insensitive"`
}

// getMetricInput holds the arguments of get_metric.
type getMetricInput struct {
	Service    string         `json:"service" jsonschema:"the service that sends the metric, as list_metrics shows it"`
	Name       string         `json:"name" jsonschema:"the metric name, as list_metrics shows it"`
	Since      string         `json:"since,omitempty" jsonschema:"how far back to look: a duration like 15m, 2h or 1d, or an RFC 3339 time (default: all points ldev has)"`
	Attributes map[string]any `json:"attributes,omitempty" jsonschema:"only the series with these attribute values, by attribute key"`
}

func listMetricsTool() *mcpsdk.Tool {
	return &mcpsdk.Tool{
		Name:        "list_metrics",
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		Description: "Lists the metrics that services sent over OpenTelemetry: name, type, unit, how many series, which" +
			" attributes split them into series, and when the last point arrived. Use it to find the service and name" +
			" for get_metric. Most SDKs send metrics once a minute, so a new metric can take that long to appear.",
	}
}

func getMetricTool() *mcpsdk.Tool {
	return &mcpsdk.Tool{
		Name:        "get_metric",
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true},
		Description: "Summarizes one metric over time, per series (one series per combination of attribute values):" +
			" gauges with their latest, min, average and max; counters with how much they grew and their rate per second;" +
			" histograms (like request durations) with count, average and p50, p95 and p99. Use list_metrics first for" +
			" the service and name.",
	}
}

func (s *Server) listMetrics(ctx context.Context, req *mcpsdk.CallToolRequest, input listMetricsInput) (*mcpsdk.CallToolResult, any, error) {
	metrics := s.telemetrySearcher.ListMetrics(search.ListMetricsOptions{})

	query := strings.ToLower(strings.TrimSpace(input.Query))
	var matching []store.MetricInfo
	for _, metric := range metrics {
		if input.Service != "" && metric.Service != input.Service {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(metric.Name), query) &&
			!strings.Contains(strings.ToLower(metric.Description), query) {
			continue
		}
		matching = append(matching, metric)
	}

	// Nothing matching is an answer, not a failed call.
	if len(matching) == 0 {
		return textResult(formatNoMetrics(input, metrics)), nil, nil
	}
	return textResult(formatMetricList(matching, s.now())), nil, nil
}

// formatMetricList writes a table of metrics, sorted by service and name as the search engine
// returns them. The description is last: it's the longest, and tabwriter doesn't pad it.
func formatMetricList(metrics []store.MetricInfo, now time.Time) string {
	var text strings.Builder
	fmt.Fprintf(&text, "now: %s\n", now.Local().Format("15:04:05 MST"))
	shown := metrics[:min(len(metrics), maxListedMetrics)]
	if len(shown) < len(metrics) {
		fmt.Fprintf(&text, "the first %d of %d matching metrics, by service and name (narrow with service or query):\n", len(shown), len(metrics))
	} else {
		fmt.Fprintf(&text, "%s, by service and name:\n", countOf(len(shown), "matching metric"))
	}

	writer := tabwriter.NewWriter(&text, 0, 0, 2, ' ', 0)
	fmt.Fprint(writer, "service\tname\ttype\tunit\tseries\tlast point\tattributes\tdescription\n")
	for _, metric := range shown {
		lastPoint := ""
		if !metric.LastPoint.IsZero() {
			lastPoint = fmt.Sprintf("%s (%s ago)", clockTime(metric.LastPoint, now), elapsedTime(metric.LastPoint, now))
		}
		fmt.Fprintf(writer, "%s\t%s\t%s\t%s\t%d\t%s\t%s\t%s\n", metric.Service, metric.Name, metric.Kind, metric.Unit,
			metric.SeriesCount, lastPoint, strings.Join(metric.AttributeKeys, ", "), firstLine(metric.Description))
	}
	writer.Flush()
	return text.String()
}

// formatNoMetrics says why list_metrics found nothing: no metrics at all, a service without any
// (with the services that have some), or filters that matched none.
func formatNoMetrics(input listMetricsInput, all []store.MetricInfo) string {
	if len(all) == 0 {
		return "ldev has received no metrics yet.\n" + metricsArriveNote + "\n"
	}
	services := metricServices(all)
	if input.Service != "" && !slices.Contains(services, input.Service) {
		return fmt.Sprintf("%s has sent no metrics; services with metrics: %s.\n%s\n", input.Service, strings.Join(services, ", "), metricsArriveNote)
	}
	if input.Service != "" {
		return fmt.Sprintf("No metric of %s matches query %q; without query, list_metrics lists all of them.\n", input.Service, input.Query)
	}
	return fmt.Sprintf("No metric matches query %q; without query, list_metrics lists all of them.\n", input.Query)
}

func (s *Server) getMetric(ctx context.Context, req *mcpsdk.CallToolRequest, input getMetricInput) (*mcpsdk.CallToolResult, any, error) {
	now := s.now()

	// timeparse's error already lists the forms it accepts, so the model can correct the call.
	from, err := timeparse.Parse(input.Since, now)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid since: %w", err)
	}

	data, err := s.telemetrySearcher.MetricData(search.MetricDataOptions{Service: input.Service, Name: input.Name, From: from})
	if errors.Is(err, search.ErrMetricNotFound) {
		return nil, nil, s.metricNotFound(input)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("could not read the metric %s of %s: %w", input.Name, input.Service, err)
	}

	if len(data.Series) == 0 {
		return textResult(fmt.Sprintf("%s %s has no points since %s (%s). Try a longer since.\n",
			input.Service, input.Name, input.Since, clockTime(from, now))), nil, nil
	}
	var series []search.SeriesData
	for _, candidate := range data.Series {
		if hasAttributeValues(candidate.Attributes, input.Attributes) {
			series = append(series, candidate)
		}
	}
	if len(series) == 0 {
		return textResult(formatNoMatchingSeries(input, data.Series)), nil, nil
	}
	return textResult(formatMetric(data.Metric, series, input.Since, now)), nil, nil
}

// metricNotFound is the error for a metric the service never sent: it lists the service's metrics,
// or the services with metrics, and which service sends a metric of that name, if one does.
func (s *Server) metricNotFound(input getMetricInput) error {
	metrics := s.telemetrySearcher.ListMetrics(search.ListMetricsOptions{})
	var names, sentBy []string
	for _, metric := range metrics {
		if metric.Service == input.Service {
			names = append(names, metric.Name)
		}
		if metric.Name == input.Name {
			sentBy = append(sentBy, metric.Service)
		}
	}

	var message string
	switch {
	case len(metrics) == 0:
		return errors.New("ldev has received no metrics yet. " + metricsArriveNote)
	case len(names) == 0:
		message = fmt.Sprintf("%s has sent no metrics; services with metrics: %s", input.Service, strings.Join(metricServices(metrics), ", "))
	default:
		message = fmt.Sprintf("%s has sent no metric named %q; its metrics are: %s", input.Service, input.Name, listSome(names))
	}
	if len(sentBy) > 0 {
		message += fmt.Sprintf(". %s is sent by: %s", input.Name, strings.Join(sentBy, ", "))
	}
	return errors.New(message)
}

// formatNoMatchingSeries says which attribute values exist, when the attributes argument matched
// no series of the metric.
func formatNoMatchingSeries(input getMetricInput, series []search.SeriesData) string {
	var filters []string
	for _, key := range slices.Sorted(maps.Keys(input.Attributes)) {
		filters = append(filters, key+"="+strconv.Quote(fmt.Sprint(input.Attributes[key])))
	}

	var text strings.Builder
	fmt.Fprintf(&text, "No series of %s %s has %s.\n", input.Service, input.Name, strings.Join(filters, ", "))
	for _, key := range slices.Sorted(maps.Keys(input.Attributes)) {
		values := map[string]bool{}
		for _, candidate := range series {
			if value, ok := candidate.Attributes[key]; ok {
				values[fmt.Sprint(value)] = true
			}
		}
		if len(values) == 0 {
			keys := map[string]bool{}
			for _, candidate := range series {
				for key := range candidate.Attributes {
					keys[key] = true
				}
			}
			fmt.Fprintf(&text, "No series has the attribute %s; the attributes are: %s.\n", key, listSome(slices.Sorted(maps.Keys(keys))))
			continue
		}
		fmt.Fprintf(&text, "%s has the values: %s.\n", key, listSome(slices.Sorted(maps.Keys(values))))
	}
	return text.String()
}

// hasAttributeValues reports whether attributes has every value in want. Values are compared as
// text, so the integer 502 matches both 502 and "502", whichever an agent sends.
func hasAttributeValues(attributes map[string]any, want map[string]any) bool {
	for key, wanted := range want {
		value, ok := attributes[key]
		if !ok || fmt.Sprint(value) != fmt.Sprint(wanted) {
			return false
		}
	}
	return true
}

// formatMetric writes what the metric is, which points the summary covers, and a table with one
// row per series. The columns depend on the kind of metric, and a line above the table says what
// they mean.
func formatMetric(metric store.MetricDescriptor, series []search.SeriesData, since string, now time.Time) string {
	labels, common := seriesLabels(series)
	order := make([]int, len(series))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return strings.Compare(labels[a], labels[b]) })

	var text strings.Builder
	fmt.Fprintf(&text, "now: %s\n", now.Local().Format("15:04:05 MST"))
	fmt.Fprintf(&text, "%s %s: %s", metric.Service, metric.Name, metric.Kind)
	if metric.Unit != "" {
		fmt.Fprintf(&text, ", unit %s", metric.Unit)
	}
	if description := firstLine(metric.Description); description != "" {
		fmt.Fprintf(&text, ", %q", description)
	}
	text.WriteString("\n")

	first, last := series[0].Points[0].Time, series[0].Points[0].Time
	for _, s := range series {
		first = minTime(first, s.Points[0].Time)
		if end := s.Points[len(s.Points)-1].Time; end.After(last) {
			last = end
		}
	}
	fmt.Fprintf(&text, "points from %s to %s", clockTime(first, now), clockTime(last, now))
	if since != "" {
		fmt.Fprintf(&text, " (since %s)", since)
	}
	if len(order) > maxMetricSeries {
		fmt.Fprintf(&text, ", the first %d of %d series by attributes (narrow with attributes)", maxMetricSeries, len(order))
		order = order[:maxMetricSeries]
	} else {
		fmt.Fprintf(&text, ", %d series", len(series))
	}
	text.WriteString("\n")
	if common != "" {
		fmt.Fprintf(&text, "attributes of every series: %s\n", common)
	}

	writer := tabwriter.NewWriter(&text, 0, 0, 2, ' ', 0)
	switch metric.Kind {
	case store.CounterKind:
		text.WriteString("total is the counter at the last point; increase is how much it grew in that time; rates are per second, rate now over the last interval\n")
		fmt.Fprint(writer, "series\ttotal\tincrease\trate now\tpeak rate\tpoints\n")
		for _, i := range order {
			fmt.Fprintf(writer, "%s\t%s\n", labels[i], counterSummary(series[i].Points))
		}
	case store.HistogramKind, store.ExponentialHistogramKind:
		text.WriteString("count, avg and percentiles cover the measurements recorded in that time; percentiles are estimated from the buckets; min and max only if the service sends them\n")
		fmt.Fprint(writer, "series\tcount\tavg\tp50\tp95\tp99\tmin\tmax\n")
		for _, i := range order {
			fmt.Fprintf(writer, "%s\t%s\n", labels[i], histogramSummary(series[i].Points))
		}
	case store.SummaryKind:
		text.WriteString("summaries cover everything since the service started, as of the last point\n")
		fmt.Fprint(writer, "series\tcount\tavg\tquantiles\n")
		for _, i := range order {
			fmt.Fprintf(writer, "%s\t%s\n", labels[i], summarySummary(series[i].Points))
		}
	default: // gauges and up-down counters
		fmt.Fprint(writer, "series\tlatest\tmin\tavg\tmax\tpoints\n")
		for _, i := range order {
			fmt.Fprintf(writer, "%s\t%s\n", labels[i], valueSummary(series[i].Points))
		}
	}
	writer.Flush()
	return text.String()
}

// seriesLabels names each series by the attributes that tell it apart from the others; the
// attributes every series shares are returned once, as common. A lone series is named by all its
// attributes.
func seriesLabels(series []search.SeriesData) (labels []string, common string) {
	labels = make([]string, len(series))
	if len(series) == 1 {
		labels[0] = formatAttributes(series[0].Attributes)
		if labels[0] == "" {
			labels[0] = "(no attributes)"
		}
		return labels, ""
	}

	keys := map[string]bool{}
	for _, s := range series {
		for key := range s.Attributes {
			keys[key] = true
		}
	}
	shared := map[string]any{}
	var differing []string
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		value, ok := series[0].Attributes[key]
		same := ok
		for _, s := range series[1:] {
			other, ok := s.Attributes[key]
			same = same && ok && fmt.Sprint(other) == fmt.Sprint(value)
		}
		if same {
			shared[key] = value
		} else {
			differing = append(differing, key)
		}
	}

	for i, s := range series {
		own := map[string]any{}
		for _, key := range differing {
			if value, ok := s.Attributes[key]; ok {
				own[key] = value
			}
		}
		labels[i] = formatAttributes(own)
		if labels[i] == "" {
			labels[i] = "(without " + strings.Join(differing, ", ") + ")"
		}
	}
	return labels, formatAttributes(shared)
}

// valueSummary is the row of a gauge or up-down counter: latest, min, avg, max and points.
func valueSummary(points []search.PointData) string {
	var latest, low, high *float64
	var sum float64
	var n int
	for _, point := range points {
		if point.Value == nil {
			continue
		}
		value := *point.Value
		latest, n, sum = point.Value, n+1, sum+value
		if low == nil || value < *low {
			low = &value
		}
		if high == nil || value > *high {
			high = &value
		}
	}
	var avg *float64
	if n > 0 {
		average := sum / float64(n)
		avg = &average
	}
	return strings.Join([]string{formatNumber(latest), formatNumber(low), formatNumber(avg), formatNumber(high), strconv.Itoa(len(points))}, "\t")
}

// counterSummary is the row of a counter: total, increase, rate now, peak rate and points.
func counterSummary(points []search.PointData) string {
	var total, increase, rateNow, peak *float64
	var grown float64
	for _, point := range points {
		if point.Value != nil {
			total = point.Value
		}
		if point.Increase != nil {
			grown += *point.Increase
			increase = &grown
		}
		rateNow = point.Rate
		if point.Rate != nil && (peak == nil || *point.Rate > *peak) {
			peak = point.Rate
		}
	}
	return strings.Join([]string{formatNumber(total), formatNumber(increase), formatRate(rateNow), formatRate(peak), strconv.Itoa(len(points))}, "\t")
}

// histogramSummary is the row of a histogram: the measurements of all its points together, with
// percentiles from their buckets added up. Points with other bucket bounds than the first (the
// service changed them) are left out of the percentiles.
func histogramSummary(points []search.PointData) string {
	var count uint64
	var sum float64
	sumKnown := true
	var bounds []float64
	var counts []uint64
	var low, high *float64
	for _, point := range points {
		if point.Count != nil {
			count += *point.Count
			if point.Sum != nil {
				sum += *point.Sum
			} else if *point.Count > 0 {
				sumKnown = false
			}
		}
		if point.Counts != nil {
			if counts == nil {
				bounds, counts = point.Bounds, make([]uint64, len(point.Counts))
			}
			if slices.Equal(point.Bounds, bounds) && len(point.Counts) == len(counts) {
				for i, c := range point.Counts {
					counts[i] += c
				}
			}
		}
		if point.Min != nil && (low == nil || *point.Min < *low) {
			low = point.Min
		}
		if point.Max != nil && (high == nil || *point.Max > *high) {
			high = point.Max
		}
	}

	var avg *float64
	if sumKnown && count > 0 {
		average := sum / float64(count)
		avg = &average
	}
	percentile := func(q float64) string {
		if counts == nil {
			return ""
		}
		// Above the highest bound, and without a max, all that's known is that it's above it.
		if high == nil && len(bounds) > 0 && inLastBucket(q, counts) {
			return ">" + formatNumber(&bounds[len(bounds)-1])
		}
		return formatNumber(search.HistogramQuantile(q, bounds, counts, low, high))
	}
	return strings.Join([]string{strconv.FormatUint(count, 10), formatNumber(avg), percentile(0.50), percentile(0.95),
		percentile(0.99), formatNumber(low), formatNumber(high)}, "\t")
}

// inLastBucket reports whether the q-quantile of the bucket counts falls in the last bucket, the
// one above the highest bound, as search.HistogramQuantile picks the bucket.
func inLastBucket(q float64, counts []uint64) bool {
	var total, below uint64
	for i, c := range counts {
		total += c
		if i < len(counts)-1 {
			below += c
		}
	}
	return counts[len(counts)-1] > 0 && q*float64(total) > float64(below)
}

// summarySummary is the row of a summary metric, from its last point: count, avg and quantiles.
func summarySummary(points []search.PointData) string {
	last := points[len(points)-1]
	count := ""
	if last.Count != nil {
		count = strconv.FormatUint(*last.Count, 10)
	}
	quantiles := make([]string, len(last.Quantiles))
	for i, quantile := range last.Quantiles {
		value := quantile.Value
		quantiles[i] = fmt.Sprintf("p%s=%s", strconv.FormatFloat(quantile.Quantile*100, 'f', -1, 64), formatNumber(&value))
	}
	return strings.Join([]string{count, formatNumber(last.Avg), strings.Join(quantiles, ", ")}, "\t")
}

// formatNumber writes a value short and exact enough to read: at most three decimals ("0.012",
// "1234.5"), and scientific notation only for the very large or small. Unknown values are empty.
func formatNumber(value *float64) string {
	if value == nil {
		return ""
	}
	v := *value
	if abs := math.Abs(v); abs != 0 && (abs >= 1e12 || abs < 0.001) {
		return strconv.FormatFloat(v, 'g', 4, 64)
	}
	text := strconv.FormatFloat(v, 'f', 3, 64)
	text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	if text == "-0" {
		return "0"
	}
	return text
}

// formatRate writes a rate per second: "12.5/s".
func formatRate(rate *float64) string {
	if rate == nil {
		return ""
	}
	return formatNumber(rate) + "/s"
}

// metricServices returns the services that sent metrics, sorted.
func metricServices(metrics []store.MetricInfo) []string {
	services := map[string]bool{}
	for _, metric := range metrics {
		services[metric.Service] = true
	}
	return slices.Sorted(maps.Keys(services))
}

// listSome joins names, and says how many more there are past maxNamesInError.
func listSome(names []string) string {
	if len(names) <= maxNamesInError {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:maxNamesInError], ", "), len(names)-maxNamesInError)
}
