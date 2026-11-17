import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { useSearchParams } from "react-router";
import {
  CartesianGrid,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
  type TooltipProps,
} from "recharts";

import { APIError, GetMetricSeries, ListMetrics } from "@/api/api";
import { Icon } from "@/components/icon";
import { PageHeading } from "@/components/page-heading";
import { SearchField } from "@/components/search-field";
import { SelectField } from "@/components/select-field";
import { useServiceNames } from "@/hooks/use-project-data";
import { displayUnit, formatAxisTick, formatMetricValue } from "@/lib/metric-format";
import type { MetricInfo, MetricPoint, MetricSeries, MetricSeriesData, MetricType } from "@/models/models";

const RANGE_OPTIONS = [
  { value: "15", label: "Last 15 minutes" },
  { value: "30", label: "Last 30 minutes" },
  { value: "60", label: "Last 1 hour" },
  { value: "180", label: "Last 3 hours" },
  { value: "360", label: "Last 6 hours" },
  { value: "720", label: "Last 12 hours" },
] as const;
type RangeValue = (typeof RANGE_OPTIONS)[number]["value"];

// How often the metric list and the charts are reloaded (while the tab is visible). Services
// export metrics every 10–60 s, so refreshing faster than every 5 s would only re-read the same data.
const REFRESH_OPTIONS = [
  { value: "-1", label: "No refresh" },
  { value: "5", label: "Every 5s" },
  { value: "10", label: "Every 10s" },
  { value: "15", label: "Every 15s" },
  { value: "30", label: "Every 30s" },
  { value: "60", label: "Every 1m" },
] as const;
type RefreshValue = (typeof REFRESH_OPTIONS)[number]["value"];
// One line per series, up to the size of the categorical palette (--series-1 … --series-8).
const MAX_SERIES = 8;

type HistogramStat = "avg" | "p50" | "p95" | "p99";
const HISTOGRAM_STATS: ReadonlyArray<{ key: HistogramStat; label: string }> = [
  { key: "avg", label: "Avg" },
  { key: "p50", label: "P50" },
  { key: "p95", label: "P95" },
  { key: "p99", label: "P99" },
];

// A selected metric is kept in the URL as "service:name". OpenTelemetry metric names can't contain
// ":", so the last ":" separates the two.
function metricKey(metric: { service: string; name: string }): string {
  return `${metric.service}:${metric.name}`;
}

function parseMetricKey(key: string): { service: string; name: string } | null {
  const i = key.lastIndexOf(":");
  return i > 0 && i < key.length - 1 ? { service: key.slice(0, i), name: key.slice(i + 1) } : null;
}

function rangeLabel(minutes: number): string {
  return RANGE_OPTIONS.find((option) => Number(option.value) === minutes)?.label.toLowerCase() ?? "";
}

const TYPE_LABELS: Record<MetricType, string> = {
  gauge: "Gauge",
  counter: "Counter",
  updowncounter: "Up-down counter",
  histogram: "Histogram",
  exponential_histogram: "Histogram",
  summary: "Summary",
};

function isHistogram(type: MetricType): boolean {
  return type === "histogram" || type === "exponential_histogram";
}

// plottedValue picks what is charted for a metric type: the rate of a counter, the chosen
// statistic of a histogram, the average of a summary, the value of anything else.
function plottedValue(type: MetricType, stat: HistogramStat): (p: MetricPoint) => number | undefined {
  if (type === "counter") return (p) => p.rate;
  if (isHistogram(type)) return (p) => p[stat];
  if (type === "summary") return (p) => p.avg;
  return (p) => p.value;
}

function plottedDescription(type: MetricType, stat: HistogramStat): string {
  if (type === "counter") return "rate per second";
  if (isHistogram(type)) return `${HISTOGRAM_STATS.find((s) => s.key === stat)?.label.toLowerCase()} per interval`;
  if (type === "summary") return "average";
  return "";
}

// useRefreshTick returns a number that changes every intervalMs while the tab is visible, and as
// soon as a hidden tab becomes visible again; data loaded with it as a dependency reloads then.
// A null interval turns automatic refreshing off. refreshNow changes it immediately.
function useRefreshTick(intervalMs: number | null): [tick: number, refreshNow: () => void] {
  const [tick, setTick] = useState(0);
  useEffect(() => {
    if (intervalMs === null) return;
    const refresh = () => {
      if (!document.hidden) setTick((t) => t + 1);
    };
    const id = window.setInterval(refresh, intervalMs);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      window.clearInterval(id);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [intervalMs]);
  return [tick, () => setTick((t) => t + 1)];
}

interface MetricList {
  metrics: MetricInfo[];
  loaded: boolean;
  error: string | null;
}

// useMetricList loads the metrics with points in the last rangeMinutes, again on every tick.
function useMetricList(rangeMinutes: number, tick: number): MetricList {
  const [list, setList] = useState<MetricList>({ metrics: [], loaded: false, error: null });
  useEffect(() => {
    let cancelled = false;
    ListMetrics({ from: new Date(Date.now() - rangeMinutes * 60_000) })
      .catch((error: unknown) => new APIError(String(error)))
      .then((result) => {
        if (cancelled) return;
        setList((previous) =>
          result instanceof APIError
            ? { ...previous, error: result.message || "Could not load metrics" } // keep the last good list
            : { metrics: result, loaded: true, error: null },
        );
      });
    return () => {
      cancelled = true;
    };
  }, [rangeMinutes, tick]);
  return list;
}

function matchesQuery(metric: MetricInfo, query: string): boolean {
  const haystack = [metric.name, metric.service, metric.description, TYPE_LABELS[metric.type], ...metric.attributeKeys]
    .join(" ")
    .toLowerCase();
  return query
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)
    .every((word) => haystack.includes(word));
}

function groupByService(metrics: MetricInfo[]): Array<[string, MetricInfo[]]> {
  const groups = new Map<string, MetricInfo[]>();
  for (const metric of metrics) {
    const group = groups.get(metric.service) ?? [];
    group.push(metric);
    groups.set(metric.service, group);
  }
  return Array.from(groups);
}

export default function MetricsPage() {
  const projectServices = useServiceNames();
  const [searchParams, setSearchParams] = useSearchParams();
  const [timeRange, setTimeRange] = useState<RangeValue>("30");
  const [refresh, setRefresh] = useState<RefreshValue>("10");

  const rangeMinutes = Number(timeRange);
  const refreshSeconds = Number(refresh);
  const [tick, refreshNow] = useRefreshTick(refreshSeconds > 0 ? refreshSeconds * 1000 : null);
  const list = useMetricList(rangeMinutes, tick);

  // Services of the Projectfile that sent no metrics in the range, so the page can say so.
  const silentServices = useMemo(() => {
    const reporting = new Set(list.metrics.map((metric) => metric.service));
    return projectServices.filter((service) => !reporting.has(service));
  }, [list.metrics, projectServices]);

  const selectedKeys = searchParams.getAll("metric");
  const selected = selectedKeys
    .map(parseMetricKey)
    .filter((metric): metric is { service: string; name: string } => metric !== null);
  const infoByKey = new Map(list.metrics.map((metric) => [metricKey(metric), metric]));

  function toggleMetric(metric: { service: string; name: string }) {
    const key = metricKey(metric);
    setSearchParams(
      (previous) => {
        const next = new URLSearchParams(previous);
        const keys = next.getAll("metric");
        next.delete("metric");
        for (const k of keys.includes(key) ? keys.filter((k) => k !== key) : [...keys, key]) {
          next.append("metric", k);
        }
        return next;
      },
      { replace: true },
    );
  }

  const range = rangeLabel(rangeMinutes);
  let emptyState: { title: string; description: string; browse?: boolean } | null = null;
  if (!list.loaded) {
    emptyState = list.error
      ? { title: "Could not load metrics", description: list.error }
      : { title: "Loading metrics…", description: "Fetching the metric list from the Localdev backend." };
  } else if (list.metrics.length === 0) {
    emptyState = {
      title: `No metrics in the ${range}`,
      description:
        "Services send metrics to localdev over OTLP; ldev sets OTEL_EXPORTER_OTLP_ENDPOINT for them. " +
        "OpenTelemetry SDKs export every 60 seconds by default, so the first metrics can take a minute to appear.",
    };
  } else if (selected.length === 0) {
    emptyState = {
      title: "Pick a metric to chart",
      description: "Search above by metric or service name, or choose one of the metrics below.",
      browse: true,
    };
  }

  return (
    <div className="page">
      <PageHeading
        compact
        eyebrow="Observability"
        title="Metrics"
        description="Gauges, counters and histograms reported by your services."
      >
        <div className="header-actions">
          <SelectField label="Time range" value={timeRange} options={RANGE_OPTIONS} onChange={setTimeRange} />
          <SelectField label="Refresh interval" value={refresh} options={REFRESH_OPTIONS} onChange={setRefresh} />
          <button className="button secondary" onClick={refreshNow}>
            <Icon name="refresh" /> Refresh
          </button>
        </div>
      </PageHeading>
      <section className="panel observability-search">
        <MetricPicker metrics={list.metrics} selectedKeys={selectedKeys} onToggle={toggleMetric} />
      </section>
      <div className="selected-metrics">
        <div>
          <span>Selected metrics</span>
          <small>{selected.length} displayed</small>
        </div>
        <div className="selected-metric-list">
          {selected.map((metric) => (
            <button
              key={metricKey(metric)}
              onClick={() => toggleMetric(metric)}
              aria-label={`Remove ${metric.name} (${metric.service})`}
              title="Remove metric"
            >
              {metric.name} · {metric.service}
              <Icon name="close" size={13} />
            </button>
          ))}
          {selected.length === 0 && <p>Use the search above to add a metric.</p>}
        </div>
      </div>
      <div className="charts-grid">
        {emptyState ? (
          <section className="panel metric-empty">
            <Icon name="search" size={22} />
            <h2>{emptyState.title}</h2>
            <p>{emptyState.description}</p>
            {emptyState.browse && (
              <MetricBrowser
                metrics={list.metrics}
                silentServices={silentServices}
                selectedKeys={selectedKeys}
                onToggle={toggleMetric}
              />
            )}
          </section>
        ) : (
          selected.map((metric, index) => (
            <MetricPanel
              key={metricKey(metric)}
              service={metric.service}
              name={metric.name}
              info={infoByKey.get(metricKey(metric))}
              rangeMinutes={rangeMinutes}
              tick={tick}
              wide={index === 0 && selected.length % 2 === 1}
              onRemove={() => toggleMetric(metric)}
            />
          ))
        )}
      </div>
    </div>
  );
}

// MetricPicker is the search field: typing filters the metrics by name, service, description,
// type and attribute keys; with an empty field it lists them all, grouped by service.
function MetricPicker({
  metrics,
  selectedKeys,
  onToggle,
}: {
  metrics: MetricInfo[];
  selectedKeys: string[];
  onToggle: (metric: MetricInfo) => void;
}) {
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  const [focusedIndex, setFocusedIndex] = useState(-1);
  const wrapRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    function closeOnOutsideClick(event: MouseEvent) {
      if (wrapRef.current && !wrapRef.current.contains(event.target as Node)) setOpen(false);
    }
    document.addEventListener("mousedown", closeOnOutsideClick);
    return () => document.removeEventListener("mousedown", closeOnOutsideClick);
  }, []);

  const matches = useMemo(() => metrics.filter((metric) => matchesQuery(metric, query)), [metrics, query]);
  // Grouped for display; keyboard navigation walks the same order.
  const groups = useMemo(() => groupByService(matches), [matches]);
  const ordered = groups.flatMap(([, group]) => group);

  function choose(metric: MetricInfo) {
    onToggle(metric);
    setOpen(false);
    setFocusedIndex(-1);
    setQuery("");
  }

  function handleKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.key === "Escape") {
      setOpen(false);
      setFocusedIndex(-1);
    } else if (event.key === "ArrowDown") {
      event.preventDefault();
      setOpen(true);
      setFocusedIndex((i) => Math.min(i + 1, ordered.length - 1));
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      setFocusedIndex((i) => Math.max(i - 1, -1));
    } else if (event.key === "Enter" && open) {
      event.preventDefault();
      const metric = ordered[focusedIndex >= 0 ? focusedIndex : 0];
      if (metric) choose(metric);
    }
  }

  let index = -1;
  return (
    <div className="metric-search-wrap" ref={wrapRef}>
      <SearchField
        value={query}
        onValueChange={(value) => {
          setQuery(value);
          setOpen(true);
          setFocusedIndex(-1);
        }}
        onFocus={() => setOpen(true)}
        onKeyDown={handleKeyDown}
        placeholder="Search metrics by name, service, description or attribute…"
        aria-label="Search metrics"
        aria-expanded={open}
        aria-controls="metric-results"
        role="combobox"
      />
      {open && (
        <div className="metric-results" id="metric-results" role="listbox">
          {groups.map(([service, group]) => (
            <div key={service} role="group" aria-label={service}>
              <h3>{service}</h3>
              {group.map((metric) => {
                index++;
                const i = index;
                const selected = selectedKeys.includes(metricKey(metric));
                return (
                  <button
                    key={metric.name}
                    role="option"
                    aria-selected={selected}
                    className={focusedIndex === i ? "focused" : ""}
                    onMouseEnter={() => setFocusedIndex(i)}
                    onClick={() => choose(metric)}
                  >
                    <span>
                      <b>{metric.name}</b>
                      <small>
                        {TYPE_LABELS[metric.type]}
                        {metric.unit && metric.unit !== "1" && ` · ${displayUnit(metric.unit)}`}
                        {metric.description && ` · ${metric.description}`}
                      </small>
                    </span>
                    <span className={selected ? "selected" : ""}>{selected ? "Selected" : "Add"}</span>
                  </button>
                );
              })}
            </div>
          ))}
          {matches.length === 0 && (
            <p>
              {query.trim()
                ? `No metrics match “${query.trim()}”. Try other words, or a longer time range.`
                : "No metrics to choose from."}
            </p>
          )}
        </div>
      )}
    </div>
  );
}

// MetricBrowser lists the metrics grouped by service, for picking one without searching, and names
// the Projectfile services that sent none.
function MetricBrowser({
  metrics,
  silentServices,
  selectedKeys,
  onToggle,
}: {
  metrics: MetricInfo[];
  silentServices: string[];
  selectedKeys: string[];
  onToggle: (metric: MetricInfo) => void;
}) {
  return (
    <div className="metric-browser">
      {groupByService(metrics).map(([service, group]) => (
        <div key={service}>
          <h3>{service}</h3>
          <div>
            {group.map((metric) => (
              <button
                key={metric.name}
                aria-pressed={selectedKeys.includes(metricKey(metric))}
                title={metric.description || undefined}
                onClick={() => onToggle(metric)}
              >
                {metric.name}
                <small>{TYPE_LABELS[metric.type]}</small>
              </button>
            ))}
          </div>
        </div>
      ))}
      {silentServices.length > 0 && (
        <p className="metric-browser-silent">
          No metrics from: {silentServices.join(", ")}. Services report metrics once they are instrumented with an
          OpenTelemetry SDK.
        </p>
      )}
    </div>
  );
}

type PanelState =
  | { status: "loading" }
  | { status: "ready"; data: MetricSeriesData; fetchedAt: number }
  | { status: "missing" }
  | { status: "error"; message: string; data?: MetricSeriesData; fetchedAt?: number };

function MetricPanel({
  service,
  name,
  info,
  rangeMinutes,
  tick,
  wide,
  onRemove,
}: {
  service: string;
  name: string;
  // From the metric list; undefined if the metric has no points in the range.
  info: MetricInfo | undefined;
  rangeMinutes: number;
  tick: number;
  wide: boolean;
  onRemove: () => void;
}) {
  const [state, setState] = useState<PanelState>({ status: "loading" });
  const [stat, setStat] = useState<HistogramStat>("p95");

  useEffect(() => {
    let cancelled = false;
    const now = Date.now();
    GetMetricSeries(service, name, { from: new Date(now - rangeMinutes * 60_000) })
      .catch((error: unknown) => new APIError(String(error)))
      .then((result) => {
        if (cancelled) return;
        if (!(result instanceof APIError)) {
          setState({ status: "ready", data: result, fetchedAt: now });
        } else if (result.status === 404) {
          setState({ status: "missing" });
        } else {
          // Keep showing the last data under the error.
          setState((previous) => ({
            status: "error",
            message: result.message,
            data: "data" in previous ? previous.data : undefined,
            fetchedAt: "fetchedAt" in previous ? previous.fetchedAt : undefined,
          }));
        }
      });
    return () => {
      cancelled = true;
    };
  }, [service, name, rangeMinutes, tick]);

  const data = "data" in state ? state.data : undefined;
  const metric = data?.metric ?? info;
  const type = metric?.type ?? "gauge";
  const valueOf = plottedValue(type, stat);
  const perSecond = type === "counter";
  const unit = metric?.unit ?? "";
  const plotted = plottedDescription(type, stat);

  const series = data?.series ?? [];
  const slots = useSeriesSlots(series.map((s) => seriesKey(s.attributes)));
  const drawn = series
    .map((s) => ({ series: s, key: seriesKey(s.attributes), slot: slots.get(seriesKey(s.attributes)) }))
    .filter((s): s is { series: MetricSeries; key: string; slot: number } => s.slot !== undefined);
  const latest = (s: MetricSeries) => {
    for (let i = s.points.length - 1; i >= 0; i--) {
      const value = valueOf(s.points[i]);
      if (value !== undefined) return value;
    }
    return undefined;
  };
  const single = series.length === 1 ? latest(series[0]) : undefined;
  const headline = single !== undefined ? formatMetricValue(single, unit, perSecond) : null;

  let message: string | null = null;
  if (state.status === "loading") message = "Loading…";
  else if (state.status === "missing")
    message = `${service} no longer reports this metric, or its points have expired. Remove it, or check the service.`;
  else if (state.status === "error" && !data) message = `Could not load the metric: ${state.message}`;
  else if (drawn.every((s) => s.series.points.every((p) => valueOf(p) === undefined)))
    message = `No data in the ${rangeLabel(rangeMinutes)}.`;

  const fetchedAt = "fetchedAt" in state && state.fetchedAt ? state.fetchedAt : Date.now();

  return (
    <section className={`panel chart-panel${wide ? " wide" : ""}`}>
      <div className="panel-head">
        <div>
          <h2>{name}</h2>
          <p className="metric-meta">
            <span className="service-tag">{service}</span>
            {metric ? TYPE_LABELS[metric.type] : "Metric"}
            {plotted && ` · ${plotted}`}
            {metric?.description && ` · ${metric.description}`}
          </p>
        </div>
        <div className="metric-panel-actions">
          {isHistogram(type) && (
            <div className="level-tabs" role="tablist" aria-label="Statistic">
              {HISTOGRAM_STATS.map((s) => (
                <button
                  key={s.key}
                  role="tab"
                  aria-selected={stat === s.key}
                  className={stat === s.key ? "active" : ""}
                  onClick={() => setStat(s.key)}
                >
                  {s.label}
                </button>
              ))}
            </div>
          )}
          {headline && (
            <span className="chart-value">
              <b>{headline.value}</b> {headline.unit}
            </span>
          )}
          <button className="row-action" onClick={onRemove} aria-label={`Remove ${name}`} title="Remove metric">
            <Icon name="close" size={14} />
          </button>
        </div>
      </div>
      {state.status === "error" && data && <p className="metric-panel-warning">Not refreshed: {state.message}</p>}
      {message ? (
        <div className="metric-panel-message">{message}</div>
      ) : (
        <>
          <SeriesChart
            series={drawn}
            valueOf={valueOf}
            unit={unit}
            perSecond={perSecond}
            from={fetchedAt - rangeMinutes * 60_000}
            to={fetchedAt}
            minZero={type === "counter" || isHistogram(type) || type === "summary"}
          />
          {series.length > 1 && (
            <ul className="metric-legend" aria-label="Series">
              {drawn.map((s) => {
                const value = latest(s.series);
                const formatted = value !== undefined ? formatMetricValue(value, unit, perSecond) : null;
                return (
                  <li key={s.key}>
                    <i style={{ background: `var(--series-${s.slot + 1})` }} />
                    <span title={seriesLabel(s.series.attributes)}>{seriesLabel(s.series.attributes)}</span>
                    <b>{formatted ? `${formatted.value} ${formatted.unit}` : "—"}</b>
                  </li>
                );
              })}
              {series.length > drawn.length && (
                <li className="more">
                  {series.length - drawn.length} more series not shown (at most {MAX_SERIES} per chart)
                </li>
              )}
            </ul>
          )}
        </>
      )}
    </section>
  );
}

function seriesKey(attributes: Record<string, string>): string {
  return JSON.stringify(Object.entries(attributes).sort(([a], [b]) => a.localeCompare(b)));
}

function seriesLabel(attributes: Record<string, string>): string {
  const entries = Object.entries(attributes);
  return entries.length === 0 ? "(no attributes)" : entries.map(([key, value]) => `${key}=${value}`).join(", ");
}

// useSeriesSlots gives each series a palette slot that it keeps for as long as it is shown, so a
// series doesn't change color when others appear or disappear. Slots of series that are gone are
// reused; series beyond the palette size get no slot and aren't drawn.
function useSeriesSlots(keys: string[]): Map<string, number> {
  const slotsRef = useRef(new Map<string, number>());
  const previous = slotsRef.current;
  const next = new Map<string, number>();
  for (const key of keys) {
    const slot = previous.get(key);
    if (slot !== undefined) next.set(key, slot);
  }
  const used = new Set(next.values());
  for (const key of keys) {
    if (next.has(key)) continue;
    let slot = 0;
    while (used.has(slot)) slot++;
    if (slot >= MAX_SERIES) continue;
    next.set(key, slot);
    used.add(slot);
  }
  useEffect(() => {
    slotsRef.current = next;
  });
  return next;
}

interface DrawnSeries {
  series: MetricSeries;
  key: string;
  slot: number;
}

type ChartRow = { time: number } & Record<string, number | undefined>;

function SeriesChart({
  series,
  valueOf,
  unit,
  perSecond,
  from,
  to,
  minZero,
}: {
  series: DrawnSeries[];
  valueOf: (p: MetricPoint) => number | undefined;
  unit: string;
  perSecond: boolean;
  from: number;
  to: number;
  minZero: boolean;
}) {
  // One row per timestamp; series exported together share their timestamps.
  const rows = useMemo(() => {
    const byTime = new Map<number, ChartRow>();
    for (const s of series) {
      for (const p of s.series.points) {
        const value = valueOf(p);
        if (value === undefined || Number.isNaN(p.time)) continue;
        const row = byTime.get(p.time) ?? { time: p.time };
        row[`s${s.slot}`] = value;
        byTime.set(p.time, row);
      }
    }
    return Array.from(byTime.values()).sort((a, b) => a.time - b.time);
  }, [series, valueOf]);

  // When the data starts inside the range (ldev was started recently), the axis starts with it
  // instead of squeezing the lines into the right edge; at least a minute is always shown.
  const start = Math.min(Math.max(from, rows[0]?.time ?? from), to - 60_000);
  const span = to - start;
  const formatTime = (time: number) =>
    new Date(time).toLocaleTimeString([], {
      hour: "2-digit",
      minute: "2-digit",
      ...(span < 15 * 60_000 ? { second: "2-digit" } : {}),
      ...(span > 12 * 3600_000 ? { weekday: "short" } : {}),
    });

  return (
    <div className="metric-chart">
      <ResponsiveContainer width="100%" height="100%">
        <LineChart data={rows} margin={{ top: 8, right: 12, bottom: 0, left: 0 }}>
          <CartesianGrid vertical={false} stroke="var(--line-soft)" />
          <XAxis
            dataKey="time"
            type="number"
            scale="time"
            domain={[start, to]}
            tickFormatter={formatTime}
            tick={{ fill: "var(--text-subtle)", fontSize: 11 }}
            tickLine={false}
            axisLine={{ stroke: "var(--line)" }}
            minTickGap={40}
          />
          <YAxis
            width={72}
            domain={minZero ? [0, "auto"] : ["auto", "auto"]}
            tickFormatter={(value: number) => formatAxisTick(value, unit, perSecond)}
            tick={{ fill: "var(--text-subtle)", fontSize: 11 }}
            tickLine={false}
            axisLine={false}
          />
          <Tooltip
            content={<SeriesTooltip series={series} unit={unit} perSecond={perSecond} />}
            cursor={{ stroke: "var(--text-subtle)", strokeWidth: 1 }}
            isAnimationActive={false}
          />
          {series.map((s) => (
            <Line
              key={s.key}
              type="linear"
              dataKey={`s${s.slot}`}
              name={seriesLabel(s.series.attributes)}
              stroke={`var(--series-${s.slot + 1})`}
              strokeWidth={2}
              // A lone point has no line to draw; show it as a dot.
              dot={rows.filter((row) => row[`s${s.slot}`] !== undefined).length === 1 ? { r: 4 } : false}
              activeDot={{ r: 4, stroke: "var(--bg)", strokeWidth: 2 }}
              connectNulls
              isAnimationActive={false}
            />
          ))}
        </LineChart>
      </ResponsiveContainer>
    </div>
  );
}

function SeriesTooltip({
  active,
  payload,
  series,
  unit,
  perSecond,
}: TooltipProps<number, string> & { series: DrawnSeries[]; unit: string; perSecond: boolean }) {
  if (!active || !payload?.length) return null;
  const row = payload[0].payload as ChartRow;
  const values = series
    .map((s) => ({ s, value: row[`s${s.slot}`] }))
    .filter((v): v is { s: DrawnSeries; value: number } => v.value !== undefined)
    .sort((a, b) => b.value - a.value);
  return (
    <div className="chart-tooltip metric-tooltip">
      <span>{new Date(row.time).toLocaleString()}</span>
      {values.map(({ s, value }) => {
        const formatted = formatMetricValue(value, unit, perSecond);
        return (
          <div key={s.key}>
            {series.length > 1 && <i style={{ background: `var(--series-${s.slot + 1})` }} />}
            {series.length > 1 && <small>{seriesLabel(s.series.attributes)}</small>}
            <b>
              {formatted.value} {formatted.unit}
            </b>
          </div>
        );
      })}
    </div>
  );
}
