package mcp

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/localdev-build/localdev/internal/search"
	"github.com/localdev-build/localdev/internal/store"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func float(v float64) *float64 { return &v }
func count(v uint64) *uint64   { return &v }

// atMinute returns 15:mm:00 on statusNow's day.
func atMinute(minute int) time.Time { return todayAt(15, minute, 0, 0) }

// Descriptors of the shop's metrics, one of each kind get_metric summarizes differently.
var (
	requestDuration = store.MetricDescriptor{Service: "gateway", Name: "http.server.request.duration", Unit: "s",
		Kind: store.HistogramKind, Temporality: store.CumulativeTemporality, Description: "Duration of HTTP server requests."}
	requestCount = store.MetricDescriptor{Service: "gateway", Name: "requests", Unit: "{request}",
		Kind: store.CounterKind, Temporality: store.CumulativeTemporality}
	jobDuration = store.MetricDescriptor{Service: "worker", Name: "job.duration", Unit: "ms", Kind: store.SummaryKind,
		Description: "How long a job took.\nSecond line of the description."}
	queueLength = store.MetricDescriptor{Service: "worker", Name: "queue.length", Kind: store.GaugeKind}
)

// shopMetrics are the metrics of projectWithEveryState, with their points as the search engine
// derives them (search.PointData), and the list list_metrics shows. POST /orders succeeded 30
// times and failed 3 times, every failure slower than the highest bucket bound (0.1 s).
func shopMetrics() *fakeTelemetrySearcher {
	bounds := []float64{0.01, 0.05, 0.1}
	return &fakeTelemetrySearcher{
		metrics: []store.MetricInfo{
			{MetricDescriptor: requestDuration, SeriesCount: 2, LastPoint: atMinute(11),
				AttributeKeys: []string{"http.request.method", "http.response.status_code", "http.route"}},
			{MetricDescriptor: requestCount, SeriesCount: 1, LastPoint: atMinute(12), AttributeKeys: []string{"route"}},
			{MetricDescriptor: jobDuration, SeriesCount: 1, LastPoint: atMinute(12)},
			{MetricDescriptor: queueLength, SeriesCount: 1, LastPoint: atMinute(12)},
		},
		metricData: map[string]search.MetricData{
			metricKey("gateway", "http.server.request.duration"): {Metric: requestDuration, Series: []search.SeriesData{
				{Attributes: map[string]any{"http.route": "/orders", "http.request.method": "POST", "http.response.status_code": int64(201)},
					Points: []search.PointData{
						{Time: atMinute(10), Count: count(10), Sum: float(0.5), Bounds: bounds, Counts: []uint64{2, 6, 2, 0}},
						{Time: atMinute(11), Count: count(20), Sum: float(1.1), Bounds: bounds, Counts: []uint64{4, 10, 5, 1}},
					}},
				{Attributes: map[string]any{"http.route": "/orders", "http.request.method": "POST", "http.response.status_code": int64(502)},
					Points: []search.PointData{
						{Time: atMinute(11), Count: count(3), Sum: float(2.2), Bounds: bounds, Counts: []uint64{0, 0, 0, 3}},
					}},
			}},
			metricKey("gateway", "requests"): {Metric: requestCount, Series: []search.SeriesData{
				{Attributes: map[string]any{"route": "/orders"}, Points: []search.PointData{
					{Time: atMinute(10), Value: float(100)},
					{Time: atMinute(11), Value: float(160), Increase: float(60), Rate: float(1)},
					{Time: atMinute(12), Value: float(190), Increase: float(30), Rate: float(0.5)},
				}},
			}},
			metricKey("worker", "job.duration"): {Metric: jobDuration, Series: []search.SeriesData{
				{Points: []search.PointData{
					{Time: atMinute(11), Count: count(30), Avg: float(11)},
					{Time: atMinute(12), Count: count(40), Avg: float(12.5), Quantiles: []store.Quantile{{Quantile: 0.5, Value: 10}, {Quantile: 0.99, Value: 48.5}}},
				}},
			}},
			metricKey("worker", "queue.length"): {Metric: queueLength, Series: []search.SeriesData{
				{Points: []search.PointData{{Time: atMinute(10), Value: float(3)}, {Time: atMinute(11), Value: float(12.25)}, {Time: atMinute(12), Value: float(0)}}},
			}},
		},
	}
}

func TestListMetrics(t *testing.T) {
	useUTCAsLocal(t)
	server := newSearchTestServer(projectWithEveryState(), shopMetrics())

	result, _, err := server.listMetrics(context.Background(), nil, listMetricsInput{})
	require.NoError(t, err)
	// Only the first line of a description; nothing in empty cells.
	assert.Equal(t, "now: 15:13:14 UTC\n"+
		"4 matching metrics, by service and name:\n"+
		"service  name                          type       unit       series  last point            attributes                                                  description\n"+
		"gateway  http.server.request.duration  histogram  s          2       15:11:00 (2m14s ago)  http.request.method, http.response.status_code, http.route  Duration of HTTP server requests.\n"+
		"gateway  requests                      counter    {request}  1       15:12:00 (1m14s ago)  route\n"+
		"worker   job.duration                  summary    ms         1       15:12:00 (1m14s ago)                                                              How long a job took.\n"+
		"worker   queue.length                  gauge                 1       15:12:00 (1m14s ago)\n",
		resultText(t, result))
}

func TestListMetricsFilters(t *testing.T) {
	tests := []struct {
		name      string
		input     listMetricsInput
		wantNames []string
	}{
		{"one service", listMetricsInput{Service: "worker"}, []string{"job.duration", "queue.length"}},
		{"query matches names, case-insensitive", listMetricsInput{Query: "DURATION"}, []string{"http.server.request.duration", "job.duration"}},
		{"query matches descriptions", listMetricsInput{Query: "how long"}, []string{"job.duration"}},
		{"service and query", listMetricsInput{Service: "gateway", Query: "duration"}, []string{"http.server.request.duration"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := newSearchTestServer(projectWithEveryState(), shopMetrics())

			result, _, err := server.listMetrics(context.Background(), nil, test.input)
			require.NoError(t, err)
			// The table starts on the third line; the name is the second column.
			var names []string
			for _, line := range strings.Split(strings.TrimSuffix(resultText(t, result), "\n"), "\n")[3:] {
				names = append(names, strings.Fields(line)[1])
			}
			assert.Equal(t, test.wantNames, names)
		})
	}
}

func TestListMetricsWithoutMatches(t *testing.T) {
	tests := []struct {
		name     string
		searcher *fakeTelemetrySearcher
		input    listMetricsInput
		want     string
	}{
		{
			name:     "no metrics at all",
			searcher: &fakeTelemetrySearcher{},
			want: "ldev has received no metrics yet.\n" +
				"A service has metrics here only if it sends them over OpenTelemetry; most SDKs send them once a" +
				" minute, so a new metric can take that long to arrive.\n",
		},
		{
			name:     "a service without metrics: the services that have some",
			searcher: shopMetrics(),
			input:    listMetricsInput{Service: "oneshot"},
			want: "oneshot has sent no metrics; services with metrics: gateway, worker.\n" +
				"A service has metrics here only if it sends them over OpenTelemetry; most SDKs send them once a" +
				" minute, so a new metric can take that long to arrive.\n",
		},
		{
			name:     "a query that matches nothing in a service",
			searcher: shopMetrics(),
			input:    listMetricsInput{Service: "worker", Query: "latency"},
			want:     "No metric of worker matches query \"latency\"; without query, list_metrics lists all of them.\n",
		},
		{
			name:     "a query that matches nothing",
			searcher: shopMetrics(),
			input:    listMetricsInput{Query: "latency"},
			want:     "No metric matches query \"latency\"; without query, list_metrics lists all of them.\n",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := newSearchTestServer(projectWithEveryState(), test.searcher)

			result, _, err := server.listMetrics(context.Background(), nil, test.input)
			require.NoError(t, err)
			assert.Equal(t, test.want, resultText(t, result))
		})
	}
}

func TestListMetricsCapsTheList(t *testing.T) {
	searcher := &fakeTelemetrySearcher{}
	for i := range 250 {
		searcher.metrics = append(searcher.metrics, store.MetricInfo{MetricDescriptor: store.MetricDescriptor{
			Service: "gateway", Name: fmt.Sprintf("runtime.metric.%03d", i), Kind: store.GaugeKind}, SeriesCount: 1, LastPoint: atMinute(12)})
	}
	server := newSearchTestServer(projectWithEveryState(), searcher)

	result, _, err := server.listMetrics(context.Background(), nil, listMetricsInput{})
	require.NoError(t, err)
	text := resultText(t, result)
	assert.Contains(t, text, "\nthe first 200 of 250 matching metrics, by service and name (narrow with service or query):\n")
	assert.Contains(t, text, "runtime.metric.199 ")
	assert.NotContains(t, text, "runtime.metric.200")
}

func TestGetMetric(t *testing.T) {
	tests := []struct {
		name  string
		input getMetricInput
		want  string
	}{
		{
			// The 502s were all slower than the highest bound, 0.1 s, and the service sends no
			// max: their percentiles are only known to be above it.
			name:  "a histogram: series named by what tells them apart, the rest shared",
			input: getMetricInput{Service: "gateway", Name: "http.server.request.duration"},
			want: "now: 15:13:14 UTC\n" +
				"gateway http.server.request.duration: histogram, unit s, \"Duration of HTTP server requests.\"\n" +
				"points from 15:10:00 to 15:11:00, 2 series\n" +
				"attributes of every series: http.request.method=\"POST\", http.route=\"/orders\"\n" +
				"count, avg and percentiles cover the measurements recorded in that time; percentiles are estimated from the buckets; min and max only if the service sends them\n" +
				"series                         count  avg    p50    p95    p99   min  max\n" +
				"http.response.status_code=201  30     0.053  0.033  0.096  >0.1\n" +
				"http.response.status_code=502  3      0.733  >0.1   >0.1   >0.1\n",
		},
		{
			name:  "a counter",
			input: getMetricInput{Service: "gateway", Name: "requests"},
			want: "now: 15:13:14 UTC\n" +
				"gateway requests: counter, unit {request}\n" +
				"points from 15:10:00 to 15:12:00, 1 series\n" +
				"total is the counter at the last point; increase is how much it grew in that time; rates are per second, rate now over the last interval\n" +
				"series           total  increase  rate now  peak rate  points\n" +
				"route=\"/orders\"  190    90        0.5/s     1/s        3\n",
		},
		{
			name:  "a gauge",
			input: getMetricInput{Service: "worker", Name: "queue.length"},
			want: "now: 15:13:14 UTC\n" +
				"worker queue.length: gauge\n" +
				"points from 15:10:00 to 15:12:00, 1 series\n" +
				"series           latest  min  avg    max    points\n" +
				"(no attributes)  0       0    5.083  12.25  3\n",
		},
		{
			name:  "since: only the points in that time",
			input: getMetricInput{Service: "worker", Name: "queue.length", Since: "2m"},
			want: "now: 15:13:14 UTC\n" +
				"worker queue.length: gauge\n" +
				"points from 15:12:00 to 15:12:00 (since 2m), 1 series\n" +
				"series           latest  min  avg  max  points\n" +
				"(no attributes)  0       0    0    0    1\n",
		},
		{
			name:  "a summary: its last point",
			input: getMetricInput{Service: "worker", Name: "job.duration"},
			want: "now: 15:13:14 UTC\n" +
				"worker job.duration: summary, unit ms, \"How long a job took.\"\n" +
				"points from 15:11:00 to 15:12:00, 1 series\n" +
				"summaries cover everything since the service started, as of the last point\n" +
				"series           count  avg   quantiles\n" +
				"(no attributes)  40     12.5  p50=10, p99=48.5\n",
		},
		{
			// The status code is an integer; agents send it as a JSON number, or as a string.
			name:  "attributes: one series, named by all its attributes",
			input: getMetricInput{Service: "gateway", Name: "http.server.request.duration", Attributes: map[string]any{"http.response.status_code": float64(502)}},
			want: "now: 15:13:14 UTC\n" +
				"gateway http.server.request.duration: histogram, unit s, \"Duration of HTTP server requests.\"\n" +
				"points from 15:11:00 to 15:11:00, 1 series\n" +
				"count, avg and percentiles cover the measurements recorded in that time; percentiles are estimated from the buckets; min and max only if the service sends them\n" +
				"series                                                                           count  avg    p50   p95   p99   min  max\n" +
				"http.request.method=\"POST\", http.response.status_code=502, http.route=\"/orders\"  3      0.733  >0.1  >0.1  >0.1\n",
		},
		{
			name:  "attributes as text",
			input: getMetricInput{Service: "gateway", Name: "http.server.request.duration", Attributes: map[string]any{"http.response.status_code": "502"}},
			want: "now: 15:13:14 UTC\n" +
				"gateway http.server.request.duration: histogram, unit s, \"Duration of HTTP server requests.\"\n" +
				"points from 15:11:00 to 15:11:00, 1 series\n" +
				"count, avg and percentiles cover the measurements recorded in that time; percentiles are estimated from the buckets; min and max only if the service sends them\n" +
				"series                                                                           count  avg    p50   p95   p99   min  max\n" +
				"http.request.method=\"POST\", http.response.status_code=502, http.route=\"/orders\"  3      0.733  >0.1  >0.1  >0.1\n",
		},
		{
			name:  "no series has the attribute value: the values there are",
			input: getMetricInput{Service: "gateway", Name: "http.server.request.duration", Attributes: map[string]any{"http.route": "/cart"}},
			want: "No series of gateway http.server.request.duration has http.route=\"/cart\".\n" +
				"http.route has the values: /orders.\n",
		},
		{
			name:  "no series has the attribute: the attributes there are",
			input: getMetricInput{Service: "gateway", Name: "http.server.request.duration", Attributes: map[string]any{"route": "/orders"}},
			want: "No series of gateway http.server.request.duration has route=\"/orders\".\n" +
				"No series has the attribute route; the attributes are: http.request.method, http.response.status_code, http.route.\n",
		},
		{
			name:  "no points in that time",
			input: getMetricInput{Service: "gateway", Name: "http.server.request.duration", Since: "1m"},
			want:  "gateway http.server.request.duration has no points since 1m (15:12:14). Try a longer since.\n",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			useUTCAsLocal(t)
			server := newSearchTestServer(projectWithEveryState(), shopMetrics())

			result, _, err := server.getMetric(context.Background(), nil, test.input)
			require.NoError(t, err)
			assert.Equal(t, test.want, resultText(t, result))
		})
	}
}

func TestGetMetricOptions(t *testing.T) {
	searcher := shopMetrics()
	server := newSearchTestServer(projectWithEveryState(), searcher)

	_, _, err := server.getMetric(context.Background(), nil, getMetricInput{Service: "gateway", Name: "requests", Since: "15m"})
	require.NoError(t, err)
	require.NotNil(t, searcher.lastMetricOptions, "the tool didn't search")
	assert.Equal(t, search.MetricDataOptions{Service: "gateway", Name: "requests", From: statusNow.Add(-15 * time.Minute)}, *searcher.lastMetricOptions)
}

func TestGetMetricCapsTheSeries(t *testing.T) {
	searcher := &fakeTelemetrySearcher{metricData: map[string]search.MetricData{metricKey("worker", "queue.length"): {Metric: queueLength}}}
	data := searcher.metricData[metricKey("worker", "queue.length")]
	for i := range 60 {
		data.Series = append(data.Series, search.SeriesData{
			Attributes: map[string]any{"queue": fmt.Sprintf("q%02d", i)},
			Points:     []search.PointData{{Time: atMinute(12), Value: float(float64(i))}},
		})
	}
	searcher.metricData[metricKey("worker", "queue.length")] = data
	server := newSearchTestServer(projectWithEveryState(), searcher)

	result, _, err := server.getMetric(context.Background(), nil, getMetricInput{Service: "worker", Name: "queue.length"})
	require.NoError(t, err)
	text := resultText(t, result)
	assert.Contains(t, text, ", the first 50 of 60 series by attributes (narrow with attributes)\n")
	assert.Contains(t, text, "queue=\"q49\"")
	assert.NotContains(t, text, "queue=\"q50\"")
}

func TestGetMetricErrors(t *testing.T) {
	tests := []struct {
		name      string
		searcher  *fakeTelemetrySearcher
		input     getMetricInput
		wantError string
	}{
		{
			name:      "a metric of another service: the service's metrics, and who sends it",
			searcher:  shopMetrics(),
			input:     getMetricInput{Service: "worker", Name: "requests"},
			wantError: `worker has sent no metric named "requests"; its metrics are: job.duration, queue.length. requests is sent by: gateway`,
		},
		{
			name:      "a misspelt name",
			searcher:  shopMetrics(),
			input:     getMetricInput{Service: "gateway", Name: "request"},
			wantError: `gateway has sent no metric named "request"; its metrics are: http.server.request.duration, requests`,
		},
		{
			name:      "a service without metrics",
			searcher:  shopMetrics(),
			input:     getMetricInput{Service: "oneshot", Name: "requests"},
			wantError: `oneshot has sent no metrics; services with metrics: gateway, worker. requests is sent by: gateway`,
		},
		{
			name:     "no metrics at all",
			searcher: &fakeTelemetrySearcher{},
			input:    getMetricInput{Service: "gateway", Name: "requests"},
			wantError: "ldev has received no metrics yet. A service has metrics here only if it sends them over OpenTelemetry;" +
				" most SDKs send them once a minute, so a new metric can take that long to arrive.",
		},
		{
			name:      "since isn't a time",
			searcher:  shopMetrics(),
			input:     getMetricInput{Service: "gateway", Name: "requests", Since: "yesterday"},
			wantError: `invalid since: "yesterday" is not a time: use a duration ago ("10m", "2h", "1d"), an RFC 3339 time or Unix milliseconds`,
		},
		{
			name:      "the search fails",
			searcher:  &fakeTelemetrySearcher{metricErr: errors.New("store closed")},
			input:     getMetricInput{Service: "gateway", Name: "requests"},
			wantError: "could not read the metric requests of gateway: store closed",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := newSearchTestServer(projectWithEveryState(), test.searcher)

			result, _, err := server.getMetric(context.Background(), nil, test.input)
			assert.Nil(t, result)
			assert.EqualError(t, err, test.wantError)
		})
	}
}

func TestMetricsOverMCP(t *testing.T) {
	useUTCAsLocal(t)
	ctx := context.Background()
	server := newSearchTestServer(projectWithEveryState(), shopMetrics())
	session := connectTestClient(t, server)

	t.Run("list_metrics", func(t *testing.T) {
		result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: "list_metrics", Arguments: map[string]any{"service": "worker"}})
		require.NoError(t, err)
		assert.False(t, result.IsError)
		direct, _, err := server.listMetrics(ctx, nil, listMetricsInput{Service: "worker"})
		require.NoError(t, err)
		assert.Equal(t, resultText(t, direct), resultText(t, result))
	})

	t.Run("get_metric, with an attribute value as a JSON number", func(t *testing.T) {
		result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: "get_metric", Arguments: map[string]any{
			"service": "gateway", "name": "http.server.request.duration", "attributes": map[string]any{"http.response.status_code": 502},
		}})
		require.NoError(t, err)
		assert.False(t, result.IsError)
		assert.Contains(t, resultText(t, result), "http.response.status_code=502, http.route=\"/orders\"  3      0.733")
	})

	t.Run("an unknown metric is a tool error the model can act on", func(t *testing.T) {
		result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: "get_metric", Arguments: map[string]any{"service": "worker", "name": "requests"}})
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Contains(t, resultText(t, result), "requests is sent by: gateway")
	})

	invalidArguments := []struct {
		name      string
		tool      string
		arguments map[string]any
	}{
		{"get_metric without a name", "get_metric", map[string]any{"service": "gateway"}},
		{"get_metric without a service", "get_metric", map[string]any{"name": "requests"}},
		{"get_metric with attributes as a list", "get_metric", map[string]any{"service": "gateway", "name": "requests", "attributes": []string{"route"}}},
		{"list_metrics with services, as search_logs calls it", "list_metrics", map[string]any{"services": []string{"gateway"}}},
	}
	for _, test := range invalidArguments {
		t.Run(test.name, func(t *testing.T) {
			result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: test.tool, Arguments: test.arguments})
			require.NoError(t, err)
			assert.True(t, result.IsError, "the call should fail: %s", resultText(t, result))
		})
	}
}

func TestSeriesLabels(t *testing.T) {
	t.Run("a series without the attribute that tells the others apart", func(t *testing.T) {
		labels, common := seriesLabels([]search.SeriesData{
			{Attributes: map[string]any{"route": "/orders", "method": "GET"}},
			{Attributes: map[string]any{"method": "GET"}},
		})
		assert.Equal(t, []string{`route="/orders"`, "(without route)"}, labels)
		assert.Equal(t, `method="GET"`, common)
	})

	t.Run("values compared as text across types", func(t *testing.T) {
		labels, common := seriesLabels([]search.SeriesData{
			{Attributes: map[string]any{"status": int64(200), "retry": true}},
			{Attributes: map[string]any{"status": int64(500), "retry": true}},
		})
		assert.Equal(t, []string{"status=200", "status=500"}, labels)
		assert.Equal(t, "retry=true", common)
	})
}

func TestFormatNumber(t *testing.T) {
	tests := []struct {
		value *float64
		want  string
	}{
		{nil, ""},
		{float(0), "0"},
		{float(math.Copysign(0, -1)), "0"},
		{float(100), "100"},
		{float(1234.5), "1234.5"},
		{float(-2.5), "-2.5"},
		{float(0.0125), "0.013"},
		{float(0.001), "0.001"},
		{float(0.0005), "0.0005"},
		{float(123456789), "123456789"},
		{float(2.5e13), "2.5e+13"},
	}
	for _, test := range tests {
		t.Run(test.want, func(t *testing.T) {
			assert.Equal(t, test.want, formatNumber(test.value))
		})
	}
}
