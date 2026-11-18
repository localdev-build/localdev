package config

import (
	"errors"
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// StoreSizes says how many records of each kind localdev keeps in memory. When a kind is full, each
// new record overwrites the oldest one.
type StoreSizes struct {
	Logs         uint
	MetricPoints uint
	TraceSpans   uint
}

// DefaultStoreSizes applies unless the Projectfile, the environment or the command line says
// otherwise.
var DefaultStoreSizes = StoreSizes{
	// 128 bytes each are allocated at start-up; message and attributes take more as logs arrive.
	Logs: 30_000,
	// 48 MB, allocated at start-up. Lasts a 10-hour workday for ~275 series exported every 10 s, or
	// ~1,650 series at the OTel SDKs' default of 60 s.
	MetricPoints: 1_000_000,
	// E.g. 5,000 requests of 10 spans each. A span with otelhttp's usual 13 attributes takes
	// ~1.25 KB (measured), so ~60 MB when full. The traces with the oldest spans are dropped whole.
	TraceSpans: 50_000,
}

// StoreSizeOverrides holds the sizes that were given explicitly; nil means not given. It is also
// the store section of the Projectfile.
type StoreSizeOverrides struct {
	Logs         *storeSize `yaml:"logs"`
	MetricPoints *storeSize `yaml:"metric_points"`
	TraceSpans   *storeSize `yaml:"trace_spans"`
}

// storeSize is a number of records.
type storeSize uint

// UnmarshalYAML accepts whole numbers only: decoding straight into an integer would turn 1.5 into
// 1. Anything else becomes 0, which validate refuses with a message naming the setting.
func (s *storeSize) UnmarshalYAML(value *yaml.Node) error {
	var size uint64
	if value.ShortTag() == "!!int" && value.Decode(&size) == nil {
		*s = storeSize(size)
	}
	return nil
}

// UnmarshalYAML refuses unknown settings, so a misspelled one isn't silently left at its default.
func (o *StoreSizeOverrides) UnmarshalYAML(section *yaml.Node) error {
	if section.Kind != yaml.MappingNode {
		return fmt.Errorf("store must be a mapping of %s", storeSizeKeys())
	}
	for i := 0; i+1 < len(section.Content); i += 2 {
		key := section.Content[i].Value
		if !slices.ContainsFunc(storeSizeSettings, func(s storeSizeSetting) bool { return s.key == key }) {
			return fmt.Errorf("unknown setting store.%s: use %s", key, storeSizeKeys())
		}
	}
	type plainOverrides StoreSizeOverrides // without this method, so decoding doesn't recurse
	return section.Decode((*plainOverrides)(o))
}

// validate refuses sizes outside the limits of their setting.
func (o StoreSizeOverrides) validate() error {
	for _, setting := range storeSizeSettings {
		if size := setting.get(o); size != nil && !setting.valid(uint64(*size)) {
			return fmt.Errorf("store.%s %s", setting.key, setting.requirement())
		}
	}
	return nil
}

// readStoreSizes returns the sizes in the store section of a Projectfile.
func readStoreSizes(contents []byte) (StoreSizeOverrides, error) {
	var document struct {
		Store StoreSizeOverrides `yaml:"store"`
	}
	if err := yaml.Unmarshal(contents, &document); err != nil {
		return StoreSizeOverrides{}, err
	}
	return document.Store, document.Store.validate()
}

// storeSizeSetting describes one configurable size.
type storeSizeSetting struct {
	key         string // in the store section of the Projectfile
	envVar      string
	flag        string
	description string
	// max keeps a mistyped value from exhausting the machine's memory at start-up: the buffers
	// are allocated in full before anything runs.
	max          uint
	defaultValue uint
	get          func(StoreSizeOverrides) *storeSize
	set          func(*StoreSizeOverrides, storeSize)
}

var storeSizeSettings = []storeSizeSetting{
	{
		key:          "logs",
		envVar:       "LDEV_STORE_LOGS",
		flag:         "store-logs",
		description:  "log records",
		max:          10_000_000,
		defaultValue: DefaultStoreSizes.Logs,
		get:          func(o StoreSizeOverrides) *storeSize { return o.Logs },
		set:          func(o *StoreSizeOverrides, size storeSize) { o.Logs = &size },
	},
	{
		key:          "metric_points",
		envVar:       "LDEV_STORE_METRIC_POINTS",
		flag:         "store-metric-points",
		description:  "metric data points",
		max:          100_000_000,
		defaultValue: DefaultStoreSizes.MetricPoints,
		get:          func(o StoreSizeOverrides) *storeSize { return o.MetricPoints },
		set:          func(o *StoreSizeOverrides, size storeSize) { o.MetricPoints = &size },
	},
	{
		key:          "trace_spans",
		envVar:       "LDEV_STORE_TRACE_SPANS",
		flag:         "store-trace-spans",
		description:  "trace spans",
		max:          10_000_000,
		defaultValue: DefaultStoreSizes.TraceSpans,
		get:          func(o StoreSizeOverrides) *storeSize { return o.TraceSpans },
		set:          func(o *StoreSizeOverrides, size storeSize) { o.TraceSpans = &size },
	},
}

// ResolveStoreSizes returns the sizes to use, starting from the defaults. Each source overrides the
// ones before it, so pass them from the weakest to the strongest: the Projectfile, the environment,
// the command line.
func ResolveStoreSizes(sources ...StoreSizeOverrides) StoreSizes {
	apply := func(target *uint, size *storeSize) {
		if size != nil {
			*target = uint(*size)
		}
	}
	sizes := DefaultStoreSizes
	for _, source := range sources {
		apply(&sizes.Logs, source.Logs)
		apply(&sizes.MetricPoints, source.MetricPoints)
		apply(&sizes.TraceSpans, source.TraceSpans)
	}
	return sizes
}

// StoreSizesFromEnvironment returns the sizes set by the LDEV_STORE_* environment variables, read
// through lookup (os.LookupEnv). A variable that is empty counts as not set.
func StoreSizesFromEnvironment(lookup func(string) (string, bool)) (StoreSizeOverrides, error) {
	var result StoreSizeOverrides
	for _, setting := range storeSizeSettings {
		value, _ := lookup(setting.envVar)
		if value = strings.TrimSpace(value); value == "" {
			continue
		}
		size, err := setting.parse(value)
		if err != nil {
			return result, fmt.Errorf("%s %w, not %q", setting.envVar, err, value)
		}
		setting.set(&result, size)
	}
	return result, nil
}

func storeSizeKeys() string {
	keys := make([]string, 0, len(storeSizeSettings))
	for _, setting := range storeSizeSettings {
		keys = append(keys, setting.key)
	}
	return strings.Join(keys, ", ")
}

func (s storeSizeSetting) valid(size uint64) bool {
	return size >= 1 && size <= uint64(s.max)
}

func (s storeSizeSetting) requirement() string {
	return fmt.Sprintf("must be a whole number between 1 and %d", s.max)
}

// parse reads a size given as text, on the command line or in the environment.
func (s storeSizeSetting) parse(value string) (storeSize, error) {
	size, err := strconv.ParseUint(value, 10, 64)
	if err != nil || !s.valid(size) {
		return 0, errors.New(s.requirement())
	}
	return storeSize(size), nil
}

// registerStoreSizeFlags defines the store size flags, which fill in overrides when parsed.
func registerStoreSizeFlags(flags *flag.FlagSet, overrides *StoreSizeOverrides) {
	for _, setting := range storeSizeSettings {
		usage := fmt.Sprintf("How many %s to keep in memory; overrides $%s and store.%s in the Projectfile (default %d)",
			setting.description, setting.envVar, setting.key, setting.defaultValue)
		flags.Func(setting.flag, usage, func(value string) error {
			size, err := setting.parse(value)
			if err != nil {
				return err
			}
			setting.set(overrides, size)
			return nil
		})
	}
}
