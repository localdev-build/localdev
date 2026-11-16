import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { Area, AreaChart, ResponsiveContainer, Tooltip, XAxis, YAxis, type TooltipProps } from "recharts";

import { Icon } from "@/components/icon";
import { PageHeading } from "@/components/page-heading";
import { SearchField } from "@/components/search-field";
import { SelectField } from "@/components/select-field";
import { useServiceNames } from "@/hooks/use-project-data";
import { useProjectStore } from "@/stores/projectStore";

type MetricKind = "counter" | "gauge" | "histogram";

interface MetricPoint {
  timestamp: number;
  value: number;
}

interface Metric {
  id: string;
  name: string;
  type: MetricKind;
  unit: string;
  description: string;
  service: string;
  data: MetricPoint[];
}

// Metric type definitions for generating mock data
const METRIC_TYPES: ReadonlyArray<{ name: string; type: MetricKind; unit: string }> = [
  { name: "CPU Usage", type: "gauge", unit: "%" },
  { name: "Memory Usage", type: "gauge", unit: "MB" },
  { name: "Request Count", type: "counter", unit: "requests" },
  { name: "Response Time", type: "histogram", unit: "ms" },
  { name: "Error Rate", type: "gauge", unit: "%" },
  { name: "Active Connections", type: "gauge", unit: "connections" },
  { name: "Disk I/O", type: "gauge", unit: "MB/s" },
  { name: "Network Throughput", type: "gauge", unit: "MB/s" },
  { name: "Database Queries", type: "counter", unit: "queries" },
  { name: "Cache Hit Rate", type: "gauge", unit: "%" },
];

const INITIAL_METRICS = ["CPU Usage", "Memory Usage", "Request Count"];

const RANGE_OPTIONS = [
  { value: "15", label: "Last 15 minutes" },
  { value: "30", label: "Last 30 minutes" },
  { value: "60", label: "Last 1 hour" },
  { value: "180", label: "Last 3 hours" },
  { value: "360", label: "Last 6 hours" },
  { value: "1440", label: "Last 24 hours" },
] as const;
type RangeValue = (typeof RANGE_OPTIONS)[number]["value"];

const CHART_COLORS = ["red", "orange", "green", "blue"] as const;
const POINTS = 30;
const MAX_SUGGESTIONS = 8;

function metricId(service: string, name: string): string {
  return `${service}::${name}`;
}

// Generate mock metrics data for given services
function generateMockMetrics(services: string[], rangeMinutes: number): Metric[] {
  return services.flatMap((service) =>
    METRIC_TYPES.map((metric) => ({
      id: metricId(service, metric.name),
      name: metric.name,
      type: metric.type,
      unit: metric.unit,
      description: `Tracks ${metric.name.toLowerCase()} for ${service}`,
      service,
      data: generateTimeSeriesData(metric.type, rangeMinutes),
    })),
  );
}

function generateTimeSeriesData(type: MetricKind, rangeMinutes: number): MetricPoint[] {
  const now = Date.now();
  const step = (rangeMinutes * 60 * 1000) / POINTS;
  const data: MetricPoint[] = [];

  for (let i = POINTS; i >= 0; i--) {
    let value: number;
    switch (type) {
      case "counter":
        value = Math.floor(Math.random() * 1000) + 500;
        break;
      case "gauge":
        value = Math.random() * 100;
        break;
      case "histogram":
        value = Math.random() * 500 + 100;
        break;
    }
    data.push({ timestamp: Math.round(now - i * step), value });
  }

  return data;
}

function formatValue(value: number, unit: string): string {
  if (unit === "%" || unit === "MB" || unit === "MB/s") {
    return value.toLocaleString(undefined, { maximumFractionDigits: 1, minimumFractionDigits: 1 });
  }
  return Math.round(value).toLocaleString();
}

function describeChange(metric: Metric): { label: string; bad: boolean } {
  const first = metric.data[0]?.value ?? 0;
  const last = metric.data[metric.data.length - 1]?.value ?? 0;
  if (first === 0) return { label: "Stable", bad: false };
  const pct = ((last - first) / Math.abs(first)) * 100;
  if (Math.abs(pct) < 1) return { label: "Stable", bad: false };
  return {
    label: `${pct > 0 ? "↗" : "↘"} ${Math.abs(pct).toFixed(1)}%`,
    bad: metric.name === "Error Rate" && pct > 0,
  };
}

function axisLabels(metric: Metric, rangeMinutes: number): string[] {
  const { data } = metric;
  if (data.length === 0) return [];
  const options: Intl.DateTimeFormatOptions =
    rangeMinutes >= 1440 ? { weekday: "short", hour: "2-digit", minute: "2-digit" } : { hour: "2-digit", minute: "2-digit" };
  return [0, 1, 2, 3].map((i) => {
    const point = data[Math.round((i * (data.length - 1)) / 3)];
    return new Date(point.timestamp).toLocaleTimeString([], options);
  });
}

export default function MetricsPage() {
  const services = useServiceNames();
  const loaded = useProjectStore((state) => state.loaded);
  const error = useProjectStore((state) => state.error);

  const [timeRange, setTimeRange] = useState<RangeValue>("30");
  const [searchQuery, setSearchQuery] = useState("");
  const [selectedMetrics, setSelectedMetrics] = useState<Set<string>>(new Set());
  // null means "all services".
  const [serviceFilter, setServiceFilter] = useState<Set<string> | null>(null);
  const [showDropdown, setShowDropdown] = useState(false);
  const [focusedIndex, setFocusedIndex] = useState(-1);
  const searchInputRef = useRef<HTMLInputElement>(null);
  const searchWrapRef = useRef<HTMLDivElement>(null);

  const rangeMinutes = Number(timeRange);
  const metrics = useMemo(() => generateMockMetrics(services, rangeMinutes), [services, rangeMinutes]);

  // Reset filters and pick a few default metrics whenever the set of services changes.
  useEffect(() => {
    setServiceFilter(null);
    setSelectedMetrics(
      services.length > 0 ? new Set(INITIAL_METRICS.map((name) => metricId(services[0], name))) : new Set(),
    );
  }, [services]);

  // Close dropdown when clicking outside
  useEffect(() => {
    function handleClickOutside(event: MouseEvent) {
      if (searchWrapRef.current && !searchWrapRef.current.contains(event.target as Node)) {
        setShowDropdown(false);
      }
    }
    document.addEventListener("mousedown", handleClickOutside);
    return () => document.removeEventListener("mousedown", handleClickOutside);
  }, []);

  const isServiceActive = (service: string) => !serviceFilter || serviceFilter.has(service);
  const activeServiceCount = serviceFilter ? serviceFilter.size : services.length;

  function toggleService(service: string) {
    setServiceFilter((previous) => {
      const next = new Set(previous ?? services);
      if (next.has(service)) {
        next.delete(service);
      } else {
        next.add(service);
      }
      return services.every((name) => next.has(name)) ? null : next;
    });
  }

  function toggleMetric(id: string) {
    setSelectedMetrics((previous) => {
      const next = new Set(previous);
      if (next.has(id)) {
        next.delete(id);
      } else {
        next.add(id);
      }
      return next;
    });
    setShowDropdown(false);
    setFocusedIndex(-1);
    setSearchQuery("");
  }

  // Get search suggestions based on query
  const searchSuggestions = useMemo(() => {
    const query = searchQuery.trim().toLowerCase();
    if (!query) return [];
    return metrics
      .filter((metric) => {
        if (serviceFilter && !serviceFilter.has(metric.service)) return false;
        return (
          metric.name.toLowerCase().includes(query) ||
          metric.description.toLowerCase().includes(query) ||
          metric.service.toLowerCase().includes(query)
        );
      })
      .slice(0, MAX_SUGGESTIONS);
  }, [metrics, searchQuery, serviceFilter]);

  // Selected metrics in the order they were added, limited to active services.
  const selectedMetricsData = useMemo(() => {
    const byId = new Map(metrics.map((metric) => [metric.id, metric]));
    return Array.from(selectedMetrics)
      .map((id) => byId.get(id))
      .filter((metric): metric is Metric => !!metric && (!serviceFilter || serviceFilter.has(metric.service)));
  }, [metrics, selectedMetrics, serviceFilter]);

  function handleSearchKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.key === "Escape") {
      setShowDropdown(false);
      setFocusedIndex(-1);
      return;
    }
    if (!showDropdown || searchSuggestions.length === 0) {
      if (event.key === "ArrowDown" && searchQuery) setShowDropdown(true);
      return;
    }

    if (event.key === "ArrowDown") {
      event.preventDefault();
      setFocusedIndex((prev) => (prev < searchSuggestions.length - 1 ? prev + 1 : prev));
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      setFocusedIndex((prev) => (prev > 0 ? prev - 1 : -1));
    } else if (event.key === "Enter") {
      event.preventDefault();
      const metric = searchSuggestions[focusedIndex >= 0 ? focusedIndex : 0];
      if (metric) toggleMetric(metric.id);
    }
  }

  let emptyState: { title: string; description: string } | null = null;
  if (services.length === 0) {
    emptyState =
      !loaded && !error
        ? { title: "Loading services…", description: "Fetching the project from the Localdev backend." }
        : {
            title: "No services available",
            description: "Metrics appear once services are defined in your Projectfile.",
          };
  } else if (activeServiceCount === 0) {
    emptyState = {
      title: "No services selected",
      description: "Select at least one service to display its metrics.",
    };
  } else if (selectedMetricsData.length === 0 && selectedMetrics.size > 0) {
    emptyState = {
      title: "Selected metrics are hidden",
      description: "Enable the services they belong to, or search for a metric above to add it.",
    };
  } else if (selectedMetricsData.length === 0) {
    emptyState = {
      title: "No metrics selected",
      description: "Search for a metric above and add it to the dashboard.",
    };
  }

  return (
    <div className="page">
      <PageHeading
        compact
        eyebrow="Observability"
        title="Metrics"
        description="Monitor resource usage and request performance."
      >
        <div className="header-actions">
          <SelectField label="Time range" value={timeRange} options={RANGE_OPTIONS} onChange={setTimeRange} />
        </div>
      </PageHeading>
      <section className="panel observability-search">
        <div className="metric-search-wrap" ref={searchWrapRef}>
          <SearchField
            inputRef={searchInputRef}
            value={searchQuery}
            onValueChange={(value) => {
              setSearchQuery(value);
              setShowDropdown(true);
              setFocusedIndex(-1);
            }}
            onFocus={() => setShowDropdown(true)}
            onKeyDown={handleSearchKeyDown}
            placeholder="Search and add metrics by name, service or description…"
            aria-label="Search metrics"
            aria-expanded={showDropdown && !!searchQuery}
            aria-controls="metric-results"
            role="combobox"
          />
          {showDropdown && searchQuery.trim() && (
            <div className="metric-results" id="metric-results" role="listbox">
              {searchSuggestions.map((metric, index) => {
                const selected = selectedMetrics.has(metric.id);
                return (
                  <button
                    key={metric.id}
                    role="option"
                    aria-selected={selected}
                    className={focusedIndex === index ? "focused" : ""}
                    onMouseEnter={() => setFocusedIndex(index)}
                    onClick={() => toggleMetric(metric.id)}
                  >
                    <span>
                      <b>{metric.name}</b>
                      <small>
                        <span className="service-tag">{metric.service}</span>
                        {metric.type} · {metric.unit}
                      </small>
                    </span>
                    <span className={selected ? "selected" : ""}>{selected ? "Selected" : "Add"}</span>
                  </button>
                );
              })}
              {searchSuggestions.length === 0 && (
                <p>No metrics match “{searchQuery.trim()}”. Try adjusting your search or service filters.</p>
              )}
            </div>
          )}
        </div>
        <div className="service-filters" aria-label="Filter metrics by service">
          <span>Services</span>
          {services.length === 0 && <p>No services available</p>}
          {services.map((service) => {
            const active = isServiceActive(service);
            return (
              <button
                key={service}
                className={active ? "active" : ""}
                aria-pressed={active}
                onClick={() => toggleService(service)}
              >
                <i />
                {service}
              </button>
            );
          })}
        </div>
      </section>
      <div className="selected-metrics">
        <div>
          <span>Selected metrics</span>
          <small>{selectedMetricsData.length} displayed</small>
        </div>
        <div className="selected-metric-list">
          {selectedMetricsData.map((metric, index) => (
            <button
              key={metric.id}
              onClick={() => toggleMetric(metric.id)}
              aria-label={`Remove ${metric.name} (${metric.service})`}
              title="Remove metric"
            >
              <i style={{ background: `var(--${CHART_COLORS[index % CHART_COLORS.length]})` }} />
              {metric.name} · {metric.service}
              <Icon name="close" size={13} />
            </button>
          ))}
          {selectedMetricsData.length === 0 && <p>Use the search above to add a metric.</p>}
        </div>
      </div>
      {!emptyState && (
        <div className="metric-stats">
          {selectedMetricsData.map((metric) => {
            const last = metric.data[metric.data.length - 1]?.value ?? 0;
            const change = describeChange(metric);
            return (
              <article key={metric.id}>
                <span title={`${metric.name} · ${metric.service}`}>
                  {metric.name} · {metric.service}
                </span>
                <strong>
                  {formatValue(last, metric.unit)}
                  <small> {metric.unit}</small>
                </strong>
                <small className={change.bad ? "bad" : ""}>{change.label}</small>
              </article>
            );
          })}
        </div>
      )}
      <div className="charts-grid">
        {!emptyState &&
          selectedMetricsData.map((metric, index) => {
            const last = metric.data[metric.data.length - 1]?.value ?? 0;
            return (
              <section
                className={`panel chart-panel${index === 0 && selectedMetricsData.length % 2 === 1 ? " wide" : ""}`}
                key={metric.id}
              >
                <div className="panel-head">
                  <div>
                    <h2>{metric.name}</h2>
                    <p>{metric.description}</p>
                  </div>
                  <span className="chart-value">
                    <b>{formatValue(last, metric.unit)}</b> {metric.unit}
                  </span>
                </div>
                <MetricChart metric={metric} color={CHART_COLORS[index % CHART_COLORS.length]} />
                <div className="chart-axis">
                  {axisLabels(metric, rangeMinutes).map((label, i) => (
                    <span key={i}>{label}</span>
                  ))}
                </div>
              </section>
            );
          })}
        {emptyState && (
          <section className="panel metric-empty">
            <Icon name="search" size={22} />
            <h2>{emptyState.title}</h2>
            <p>{emptyState.description}</p>
          </section>
        )}
      </div>
    </div>
  );
}

function MetricChart({ metric, color }: { metric: Metric; color: string }) {
  const gradientId = `metric-fill-${useId().replace(/[^a-zA-Z0-9_-]/g, "")}`;
  return (
    <div className={`chart ${color}`}>
      <ResponsiveContainer width="100%" height="100%">
        <AreaChart data={metric.data} margin={{ top: 4, right: 0, bottom: 0, left: 0 }}>
          <defs>
            <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0" stopColor="currentColor" stopOpacity={0.24} />
              <stop offset="1" stopColor="currentColor" stopOpacity={0} />
            </linearGradient>
          </defs>
          <XAxis dataKey="timestamp" type="number" domain={["dataMin", "dataMax"]} hide />
          <YAxis hide domain={[0, "auto"]} />
          <Tooltip
            content={<ChartTooltip unit={metric.unit} />}
            cursor={{ strokeWidth: 1 }}
            isAnimationActive={false}
          />
          <Area
            type="linear"
            dataKey="value"
            stroke="currentColor"
            strokeWidth={1.5}
            fill={`url(#${gradientId})`}
            dot={false}
            activeDot={{ r: 3, strokeWidth: 0, fill: "currentColor" }}
            isAnimationActive={false}
          />
        </AreaChart>
      </ResponsiveContainer>
    </div>
  );
}

function ChartTooltip({ active, payload, unit }: TooltipProps<number, string> & { unit: string }) {
  if (!active || !payload?.length) return null;
  const point = payload[0].payload as MetricPoint;
  return (
    <div className="chart-tooltip">
      <span>{new Date(point.timestamp).toLocaleString()}</span>
      <b>
        {formatValue(point.value, unit)} {unit}
      </b>
    </div>
  );
}
