package config

import (
	"flag"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const servicesSection = "services:\n  api:\n    command: ./api\n"

func size(value storeSize) *storeSize { return &value }

func storeSizesOf(t *testing.T, contents string) StoreSizeOverrides {
	t.Helper()
	spec, err := parseProjectfile([]byte(contents))
	require.NoError(t, err)
	return spec.StoreSizes()
}

func parseStoreFlags(args ...string) (StoreSizeOverrides, error) {
	var overrides StoreSizeOverrides
	flags := flag.NewFlagSet("ldev", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	registerStoreSizeFlags(flags, &overrides)
	return overrides, flags.Parse(args)
}

func TestStoreSizesDefaultWhenNothingIsGiven(t *testing.T) {
	assert.Equal(t, DefaultStoreSizes, ResolveStoreSizes(storeSizesOf(t, servicesSection), StoreSizeOverrides{}))
	assert.Equal(t, StoreSizes{Logs: 30_000, MetricPoints: 1_000_000, TraceSpans: 50_000}, DefaultStoreSizes)
}

func TestStoreSizesFromTheProjectfile(t *testing.T) {
	sizes := storeSizesOf(t, "store:\n  logs: 100\n  metric_points: 2_000\n  trace_spans: 300\n"+servicesSection)
	assert.Equal(t, StoreSizes{Logs: 100, MetricPoints: 2_000, TraceSpans: 300}, ResolveStoreSizes(sizes, StoreSizeOverrides{}))
}

func TestStoreSizesKeepDefaultsForWhatIsNotGiven(t *testing.T) {
	for name, section := range map[string]string{
		"one key":   "store:\n  logs: 100\n",
		"empty key": "store:\n  logs: 100\n  trace_spans:\n",
	} {
		t.Run(name, func(t *testing.T) {
			got := ResolveStoreSizes(storeSizesOf(t, section+servicesSection), StoreSizeOverrides{})
			assert.Equal(t, StoreSizes{Logs: 100, MetricPoints: DefaultStoreSizes.MetricPoints, TraceSpans: DefaultStoreSizes.TraceSpans}, got)
		})
	}
	assert.Equal(t, DefaultStoreSizes, ResolveStoreSizes(storeSizesOf(t, "store:\n"+servicesSection), StoreSizeOverrides{}))
}

func TestStoreSizeFlagsWinOverTheProjectfile(t *testing.T) {
	projectfile := storeSizesOf(t, "store:\n  logs: 100\n  metric_points: 200\n"+servicesSection)
	commandLine, err := parseStoreFlags("-store-logs", "111", "-store-trace-spans=333")
	require.NoError(t, err)

	assert.Equal(t, StoreSizes{Logs: 111, MetricPoints: 200, TraceSpans: 333}, ResolveStoreSizes(projectfile, commandLine))
}

// environment is a stand-in for os.LookupEnv.
func environment(variables map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, ok := variables[name]
		return value, ok
	}
}

func TestStoreSizesFromTheEnvironment(t *testing.T) {
	overrides, err := StoreSizesFromEnvironment(environment(map[string]string{
		"LDEV_STORE_LOGS":          "100",
		"LDEV_STORE_METRIC_POINTS": "200",
		"LDEV_STORE_TRACE_SPANS":   "300",
	}))
	require.NoError(t, err)
	assert.Equal(t, StoreSizes{Logs: 100, MetricPoints: 200, TraceSpans: 300}, ResolveStoreSizes(overrides))
}

func TestStoreSizesIgnoreUnsetAndEmptyVariables(t *testing.T) {
	overrides, err := StoreSizesFromEnvironment(environment(map[string]string{
		"LDEV_STORE_LOGS":          "",
		"LDEV_STORE_METRIC_POINTS": "   ",
	}))
	require.NoError(t, err)
	assert.Equal(t, StoreSizeOverrides{}, overrides)
}

func TestStoreSizeSourcesOverrideEachOtherInOrder(t *testing.T) {
	projectfile := storeSizesOf(t, "store:\n  logs: 1\n  metric_points: 2\n  trace_spans: 3\n"+servicesSection)
	fromEnvironment, err := StoreSizesFromEnvironment(environment(map[string]string{
		"LDEV_STORE_METRIC_POINTS": "20",
		"LDEV_STORE_TRACE_SPANS":   "30",
	}))
	require.NoError(t, err)
	commandLine, err := parseStoreFlags("-store-trace-spans=300")
	require.NoError(t, err)

	got := ResolveStoreSizes(projectfile, fromEnvironment, commandLine)
	assert.Equal(t, StoreSizes{Logs: 1, MetricPoints: 20, TraceSpans: 300}, got)
}

func TestStoreSizesRefuseInvalidVariables(t *testing.T) {
	cases := map[string]struct{ name, value, want string }{
		"zero":      {"LDEV_STORE_LOGS", "0", `LDEV_STORE_LOGS must be a whole number between 1 and 10000000, not "0"`},
		"negative":  {"LDEV_STORE_LOGS", "-5", "LDEV_STORE_LOGS must be"},
		"too large": {"LDEV_STORE_METRIC_POINTS", "100000001", "LDEV_STORE_METRIC_POINTS must be"},
		"fraction":  {"LDEV_STORE_TRACE_SPANS", "1.5", "LDEV_STORE_TRACE_SPANS must be"},
		"text":      {"LDEV_STORE_TRACE_SPANS", "many", "LDEV_STORE_TRACE_SPANS must be"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := StoreSizesFromEnvironment(environment(map[string]string{c.name: c.value}))
			assert.ErrorContains(t, err, c.want)
		})
	}
}

func TestStoreSizeFlagsAreNotSetUnlessGiven(t *testing.T) {
	overrides, err := parseStoreFlags()
	require.NoError(t, err)
	assert.Equal(t, StoreSizeOverrides{}, overrides)
}

func TestStoreSizeLimitsAreAccepted(t *testing.T) {
	sizes := storeSizesOf(t, "store:\n  logs: 1\n  metric_points: 100000000\n  trace_spans: 10000000\n"+servicesSection)
	assert.Equal(t, StoreSizeOverrides{Logs: size(1), MetricPoints: size(100_000_000), TraceSpans: size(10_000_000)}, sizes)

	flags, err := parseStoreFlags("-store-logs=10000000", "-store-metric-points=1")
	require.NoError(t, err)
	assert.Equal(t, StoreSizeOverrides{Logs: size(10_000_000), MetricPoints: size(1)}, flags)
}

func TestProjectfileRefusesInvalidStoreSizes(t *testing.T) {
	cases := map[string]struct{ section, want string }{
		"zero":           {"store:\n  logs: 0\n", "store.logs must be a whole number between 1 and 10000000"},
		"negative":       {"store:\n  logs: -5\n", "store.logs must be"},
		"too large":      {"store:\n  logs: 10000001\n", "store.logs must be"},
		"beyond uint64":  {"store:\n  metric_points: 99999999999999999999999\n", "store.metric_points must be"},
		"fraction":       {"store:\n  trace_spans: 1.5\n", "store.trace_spans must be"},
		"exponent":       {"store:\n  trace_spans: 1e6\n", "store.trace_spans must be"},
		"text":           {"store:\n  logs: many\n", "store.logs must be"},
		"quoted number":  {"store:\n  logs: \"100\"\n", "store.logs must be"},
		"boolean":        {"store:\n  logs: true\n", "store.logs must be"},
		"list":           {"store:\n  logs: [1]\n", "store.logs must be"},
		"misspelled key": {"store:\n  log: 100\n", "unknown setting store.log: use logs, metric_points, trace_spans"},
		"not a mapping":  {"store: 100\n", "store must be a mapping"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := parseProjectfile([]byte(c.section + servicesSection))
			assert.ErrorContains(t, err, c.want)
		})
	}
}

func TestStoreSectionCanComeFromAnAlias(t *testing.T) {
	sizes := storeSizesOf(t, "x-small: &small\n  logs: 7\nstore: *small\n"+servicesSection)
	assert.Equal(t, StoreSizeOverrides{Logs: size(7)}, sizes)
}

func TestStoreSizeFlagsRefuseInvalidValues(t *testing.T) {
	for _, args := range [][]string{
		{"-store-logs=0"},
		{"-store-logs=-5"},
		{"-store-logs=10000001"},
		{"-store-metric-points=100000001"},
		{"-store-trace-spans=10000001"},
		{"-store-logs=1.5"},
		{"-store-logs=many"},
		{"-store-logs="},
		{"-store-logs"},
	} {
		t.Run(args[0], func(t *testing.T) {
			_, err := parseStoreFlags(args...)
			assert.Error(t, err)
		})
	}
}

func TestSavingTheEnvironmentKeepsTheStoreSection(t *testing.T) {
	contents := "store:\n  logs: 100 # enough for now\n" + servicesSection
	desired := environmentOf(t, contents)
	desired.Services["api"]["A"] = "b"

	updated, err := updateEnvironment([]byte(contents), desired)
	require.NoError(t, err)
	assert.Equal(t, contents+"    env:\n      A: b\n", string(updated))
}
