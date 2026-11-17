import { useEffect, useMemo, useState } from "react";
import { useNavigate, useSearchParams } from "react-router";

import { APIError, GetTrace, ListTraces, type Trace, type TraceList } from "@/api/api";
import { Icon } from "@/components/icon";
import { PageHeading } from "@/components/page-heading";
import { SearchField } from "@/components/search-field";
import { SelectField } from "@/components/select-field";
import { ServiceFilter } from "@/components/service-filter";
import { SideDrawer } from "@/components/side-drawer";
import { StatusPill, type PillTone } from "@/components/status-pill";
import { useServiceNames } from "@/hooks/use-project-data";
import { useRefreshTick } from "@/hooks/use-refresh-tick";
import { capitalize, formatClock, formatDuration, formatShortDate, isSameDay } from "@/lib/format";
import { processStatusLabel, processStatusTone } from "@/lib/process-status";
import { RANGE_OPTIONS, REFRESH_OPTIONS, rangeLabel, type RangeValue, type RefreshValue } from "@/lib/time-range";
import type { Interruption, ProcessStatus, TraceSpan, TraceSummary } from "@/models/models";
import { useProjectStore } from "@/stores/projectStore";

type StatusTab = "all" | "ok" | "error";
const STATUS_TABS: ReadonlyArray<{ key: StatusTab; label: string }> = [
  { key: "all", label: "All traces" },
  { key: "ok", label: "OK" },
  { key: "error", label: "Errors" },
];

const DURATION_OPTIONS = [
  { value: "0", label: "Any duration" },
  { value: "1", label: "≥ 1 ms" },
  { value: "10", label: "≥ 10 ms" },
  { value: "100", label: "≥ 100 ms" },
  { value: "1000", label: "≥ 1 s" },
] as const;
type DurationValue = (typeof DURATION_OPTIONS)[number]["value"];

// The newest traces shown; the summary says how many more matched.
const TRACE_LIMIT = 200;
const SEARCH_DEBOUNCE_MS = 300;

function collectorPill(status: ProcessStatus): { tone: PillTone; label: string } {
  switch (status) {
    case "running":
      return { tone: "success", label: "Collector running" };
    case "unknown":
      return { tone: "neutral", label: "Collector status unknown" };
    default:
      return { tone: processStatusTone(status), label: `Collector ${processStatusLabel(status).toLowerCase()}` };
  }
}

function percentile(sortedValues: number[], p: number): number {
  if (sortedValues.length === 0) return 0;
  const index = Math.min(sortedValues.length - 1, Math.ceil((p / 100) * sortedValues.length) - 1);
  return sortedValues[Math.max(0, index)];
}

function useDebounced<T>(value: T, delayMs: number): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const id = window.setTimeout(() => setDebounced(value), delayMs);
    return () => window.clearTimeout(id);
  }, [value, delayMs]);
  return debounced;
}

// summarize builds a trace-list entry from a trace's spans (for a trace opened by link, which
// may not be in the list).
function summarize(traceId: string, { spans, interruptions }: Trace): TraceSummary {
  const root = spans.find((s) => !s.parentSpanId);
  const start = Math.min(...spans.map((s) => s.start));
  const end = Math.max(...spans.map((s) => s.start + s.durationMs));
  return {
    traceId,
    // Spans are sorted by start time, so without a root the earliest span stands in.
    rootName: (root ?? spans[0]).name,
    rootService: (root ?? spans[0]).service,
    rootMissing: root === undefined,
    start,
    durationMs: end - start,
    spanCount: spans.length,
    errorCount: spans.filter((s) => s.status === "error").length,
    services: Array.from(new Set(spans.map((s) => s.service))).sort(),
    interruptions,
  };
}

// failed: a span failed, or a service process stopped while the trace was in progress.
function failed(trace: TraceSummary): boolean {
  return trace.errorCount > 0 || trace.interruptions.length > 0;
}

function describeInterruption(i: Interruption): string {
  const how = i.crashed ? `crashed (${i.reason})` : "exited";
  return `${i.service} ${how} at ${new Date(i.at).toLocaleTimeString()}`;
}

interface ListState {
  list: TraceList | null;
  error: string | null;
}

export default function TracesPage() {
  const projectServices = useServiceNames();
  const collectorStatus = useProjectStore((state) => state.status.collector.status);
  const [searchParams, setSearchParams] = useSearchParams();
  // A trace opened from a link (?trace=…), e.g. from a log line.
  const linkedTraceId = searchParams.get("trace")?.toLowerCase() ?? null;

  const [timeRange, setTimeRange] = useState<RangeValue>("30");
  const [refresh, setRefresh] = useState<RefreshValue>("10");
  const [searchQuery, setSearchQuery] = useState("");
  const [statusTab, setStatusTab] = useState<StatusTab>("all");
  const [minDuration, setMinDuration] = useState<DurationValue>("0");
  // null means "all services".
  const [serviceFilter, setServiceFilter] = useState<Set<string> | null>(null);
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [selected, setSelected] = useState<{ span: TraceSpan; spans: TraceSpan[] } | null>(null);
  // Every service seen in a trace so far, so the filter keeps offering services that the
  // current filter hides.
  const [seenServices, setSeenServices] = useState<Set<string>>(new Set());

  const rangeMinutes = Number(timeRange);
  const refreshSeconds = Number(refresh);
  const [tick, refreshNow] = useRefreshTick(refreshSeconds > 0 ? refreshSeconds * 1000 : null);
  const query = useDebounced(searchQuery, SEARCH_DEBOUNCE_MS);
  const serviceKey = serviceFilter ? Array.from(serviceFilter).sort().join(",") : null;

  const [state, setState] = useState<ListState>({ list: null, error: null });
  useEffect(() => {
    if (serviceKey === "") {
      // No service selected: nothing can match.
      setState({ list: { traces: [], total: 0 }, error: null });
      return;
    }
    let cancelled = false;
    ListTraces({
      from: new Date(Date.now() - rangeMinutes * 60_000),
      services: serviceKey === null ? undefined : serviceKey.split(","),
      status: statusTab === "all" ? undefined : statusTab,
      minDurationMs: Number(minDuration),
      query,
      limit: TRACE_LIMIT,
    })
      .catch((error: unknown) => new APIError(String(error)))
      .then((result) => {
        if (cancelled) return;
        if (result instanceof APIError) {
          setState((previous) => ({ ...previous, error: result.message || "Could not load traces" }));
          return;
        }
        setState({ list: result, error: null });
        setSeenServices((previous) => {
          const added = result.traces.flatMap((t) => t.services).filter((s) => !previous.has(s));
          return added.length ? new Set([...previous, ...added]) : previous;
        });
      });
    return () => {
      cancelled = true;
    };
  }, [rangeMinutes, serviceKey, statusTab, minDuration, query, tick]);

  const allServices = useMemo(
    () => Array.from(new Set([...projectServices, ...seenServices])).sort(),
    [projectServices, seenServices],
  );

  // A linked trace is fetched on its own: it may be older than the range or filtered out.
  const [linked, setLinked] = useState<{ id: string; trace: Trace | null; missing: boolean } | null>(null);
  useEffect(() => {
    if (!linkedTraceId) {
      setLinked(null);
      return;
    }
    let cancelled = false;
    GetTrace(linkedTraceId)
      .catch((error: unknown) => new APIError(String(error)))
      .then((result) => {
        if (cancelled) return;
        setLinked({ id: linkedTraceId, trace: result instanceof APIError ? null : result, missing: result instanceof APIError });
      });
    setExpanded((previous) => new Set([...previous, linkedTraceId]));
    return () => {
      cancelled = true;
    };
  }, [linkedTraceId]);

  function toggleTrace(id: string) {
    setExpanded((previous) => {
      const next = new Set(previous);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  const traces = useMemo(() => state.list?.traces ?? [], [state.list]);
  const linkedSummary = linked?.trace?.spans.length ? summarize(linked.id, linked.trace) : null;
  const rows = linkedSummary ? [linkedSummary, ...traces.filter((t) => t.traceId !== linkedSummary.traceId)] : traces;

  const summary = useMemo(() => {
    const durations = traces.map((t) => t.durationMs).sort((a, b) => a - b);
    const errors = traces.filter(failed).length;
    return {
      shown: traces.length,
      total: state.list?.total ?? 0,
      average: traces.length ? durations.reduce((sum, d) => sum + d, 0) / traces.length : 0,
      p95: percentile(durations, 95),
      errorRate: traces.length ? (errors / traces.length) * 100 : 0,
    };
  }, [traces, state.list]);

  const filtered = query.trim() !== "" || statusTab !== "all" || minDuration !== "0" || serviceFilter !== null;
  let empty: string | null = null;
  if (!state.list) {
    empty = state.error ? `Could not load traces: ${state.error}` : "Loading traces…";
  } else if (rows.length === 0) {
    empty = filtered
      ? "No traces match your search or filters."
      : `No traces in the ${rangeLabel(rangeMinutes)}. Services send traces to localdev over OTLP; ldev sets OTEL_EXPORTER_OTLP_ENDPOINT for them.`;
  }

  const collector = collectorPill(collectorStatus);
  const now = new Date();

  return (
    <div className="page">
      <PageHeading
        compact
        eyebrow="Observability"
        title="Traces"
        description="Follow requests across services and identify bottlenecks."
      >
        <div className="header-actions">
          <StatusPill tone={collector.tone}>{collector.label}</StatusPill>
          <SelectField label="Time range" value={timeRange} options={RANGE_OPTIONS} onChange={setTimeRange} />
          <SelectField label="Refresh interval" value={refresh} options={REFRESH_OPTIONS} onChange={setRefresh} />
          <button className="button secondary" onClick={refreshNow}>
            <Icon name="refresh" /> Refresh
          </button>
        </div>
      </PageHeading>
      <section className="panel traces-panel">
        <div className="toolbar">
          <SearchField
            value={searchQuery}
            onValueChange={setSearchQuery}
            placeholder="Search by trace ID, root operation or service…"
            aria-label="Search traces"
          />
          <div className="level-tabs" role="tablist" aria-label="Trace status">
            {STATUS_TABS.map((tab) => (
              <button
                key={tab.key}
                role="tab"
                aria-selected={statusTab === tab.key}
                className={statusTab === tab.key ? "active" : ""}
                onClick={() => setStatusTab(tab.key)}
              >
                {tab.label}
              </button>
            ))}
          </div>
          <SelectField label="Minimum duration" value={minDuration} options={DURATION_OPTIONS} onChange={setMinDuration} />
          <ServiceFilter services={allServices} selected={serviceFilter} onChange={setServiceFilter} />
        </div>
        <div className="trace-summary">
          <div>
            <span>Traces</span>
            <b>
              {summary.total.toLocaleString()}
              {summary.total > summary.shown && <small> · newest {summary.shown} shown</small>}
            </b>
          </div>
          <div>
            <span>Average duration</span>
            <b>{summary.shown ? formatDuration(summary.average) : "—"}</b>
          </div>
          <div>
            <span>P95 duration</span>
            <b>{summary.shown ? formatDuration(summary.p95) : "—"}</b>
          </div>
          <div>
            <span>With errors</span>
            <b>{summary.shown ? `${summary.errorRate.toFixed(1)}%` : "—"}</b>
          </div>
        </div>
        {linked?.missing && (
          <div className="trace-notice">
            Trace <code>{linked.id}</code> wasn't found: it was never received, or it was dropped to make room for
            newer traces.
            <button className="text-button" onClick={() => setSearchParams({}, { replace: true })}>
              Dismiss
            </button>
          </div>
        )}
        {state.error && state.list && <div className="trace-notice">Not refreshed: {state.error}</div>}
        <div className="trace-table">
          <div className="trace-row trace-labels">
            <span>Root operation</span>
            <span>Service</span>
            <span>Status</span>
            <span>Spans</span>
            <span>Duration</span>
            <span>Started</span>
            <span />
          </div>
          {rows.map((trace) => {
            const isExpanded = expanded.has(trace.traceId);
            const others = trace.services.filter((s) => s !== trace.rootService).length;
            return (
              <div
                className={`trace-entry${isExpanded ? " expanded" : ""}${trace.traceId === linkedTraceId ? " linked" : ""}`}
                key={trace.traceId}
              >
                <button
                  className="trace-row"
                  onClick={() => toggleTrace(trace.traceId)}
                  aria-expanded={isExpanded}
                >
                  <span className="trace-operation">
                    <b>
                      {trace.rootName || "(unnamed)"}
                      {trace.rootMissing && (
                        <small
                          className="trace-badge"
                          title="The root span hasn't been received (yet); the earliest span is shown instead."
                        >
                          root missing
                        </small>
                      )}
                    </b>
                    <code>{trace.traceId}</code>
                  </span>
                  <span className="trace-services">
                    <span className="service-tag">{trace.rootService}</span>
                    {others > 0 && <small title={trace.services.join(", ")}>+{others}</small>}
                  </span>
                  <TraceStatus trace={trace} />
                  <span>{trace.spanCount}</span>
                  <span className="trace-duration">{formatDuration(trace.durationMs)}</span>
                  <code title={new Date(trace.start).toLocaleString()}>
                    {isSameDay(new Date(trace.start), now)
                      ? formatClock(trace.start)
                      : `${formatShortDate(trace.start)} ${formatClock(trace.start)}`}
                  </code>
                  <span className="trace-toggle">
                    <Icon name="chevron" size={15} />
                  </span>
                </button>
                {isExpanded && (
                  <TraceDetail
                    trace={trace}
                    tick={tick}
                    onSelectSpan={(span, spans) => setSelected({ span, spans })}
                  />
                )}
              </div>
            );
          })}
          {empty && <div className="empty">{empty}</div>}
        </div>
      </section>
      <SideDrawer
        open={selected !== null}
        onClose={() => setSelected(null)}
        label="Span details"
        title={selected?.span.name ?? ""}
      >
        {selected && <SpanDetail span={selected.span} spans={selected.spans} />}
      </SideDrawer>
    </div>
  );
}

// TraceStatus is the trace's outcome. Without its root span a trace is "incomplete", not OK: the
// root may still be running, or its process died before reporting it (which no span records).
function TraceStatus({ trace }: { trace: TraceSummary }) {
  if (trace.interruptions.length > 0) {
    return (
      <span className="trace-status error" title={trace.interruptions.map(describeInterruption).join("; ")}>
        INTERRUPTED
      </span>
    );
  }
  if (trace.errorCount > 0) {
    return (
      <span className="trace-status error">
        {trace.errorCount} ERROR{trace.errorCount > 1 ? "S" : ""}
      </span>
    );
  }
  if (trace.rootMissing) {
    return (
      <span
        className="trace-status incomplete"
        title="The root span hasn't been received: it may still be running, or its process stopped before reporting it."
      >
        INCOMPLETE
      </span>
    );
  }
  return <span className="trace-status ok">OK</span>;
}

interface WaterfallRow {
  span: TraceSpan;
  depth: number;
  // The span has a parent that hasn't been received (yet).
  orphan: boolean;
}

// waterfall orders spans depth-first, so children sit under their parent, siblings by start
// time. Spans whose parent isn't in the trace are shown at the top level.
function waterfall(spans: TraceSpan[]): WaterfallRow[] {
  const ids = new Set(spans.map((s) => s.spanId));
  const children = new Map<string, TraceSpan[]>();
  const roots: TraceSpan[] = [];
  for (const span of spans) {
    if (span.parentSpanId && ids.has(span.parentSpanId)) {
      const siblings = children.get(span.parentSpanId) ?? [];
      siblings.push(span);
      children.set(span.parentSpanId, siblings);
    } else {
      roots.push(span);
    }
  }
  const byStart = (a: TraceSpan, b: TraceSpan) => a.start - b.start;

  const rows: WaterfallRow[] = [];
  const visited = new Set<string>();
  function visit(span: TraceSpan, depth: number) {
    if (visited.has(span.spanId)) return; // guards against a malformed parent cycle
    visited.add(span.spanId);
    rows.push({ span, depth, orphan: span.parentSpanId !== "" && !ids.has(span.parentSpanId) });
    for (const child of (children.get(span.spanId) ?? []).sort(byStart)) visit(child, depth + 1);
  }
  for (const root of roots.sort(byStart)) visit(root, 0);
  return rows;
}

type DetailState =
  | { status: "loading" }
  | { status: "ready"; trace: Trace }
  | { status: "missing" }
  | { status: "error"; message: string };

function TraceDetail({
  trace,
  tick,
  onSelectSpan,
}: {
  trace: TraceSummary;
  tick: number;
  onSelectSpan: (span: TraceSpan, spans: TraceSpan[]) => void;
}) {
  const navigate = useNavigate();
  const [state, setState] = useState<DetailState>({ status: "loading" });

  // Reloaded on refresh: spans of a trace keep arriving from other services.
  useEffect(() => {
    let cancelled = false;
    GetTrace(trace.traceId)
      .catch((error: unknown) => new APIError(String(error)))
      .then((result) => {
        if (cancelled) return;
        if (!(result instanceof APIError)) setState({ status: "ready", trace: result });
        else if (result.status === 404) setState({ status: "missing" });
        else setState((previous) => (previous.status === "ready" ? previous : { status: "error", message: result.message }));
      });
    return () => {
      cancelled = true;
    };
  }, [trace.traceId, tick]);

  const spans = useMemo(() => (state.status === "ready" ? state.trace.spans : []), [state]);
  // The detail is fresher than the list entry: it may know of a crash the list doesn't yet.
  const interruptions = state.status === "ready" ? state.trace.interruptions : trace.interruptions;
  const rows = useMemo(() => waterfall(spans), [spans]);
  const start = spans.length ? Math.min(...spans.map((s) => s.start)) : trace.start;
  const end = spans.length ? Math.max(...spans.map((s) => s.start + s.durationMs)) : trace.start + trace.durationMs;
  const total = Math.max(end - start, 0.001);

  return (
    <div className="trace-detail">
      <div className="trace-meta">
        <div>
          <span>Trace ID</span>
          <code>{trace.traceId}</code>
        </div>
        <div>
          <span>Started</span>
          <b>
            {formatShortDate(trace.start)} · {formatClock(trace.start)}
          </b>
        </div>
        <div>
          <span>Total duration</span>
          <b>{formatDuration(end - start)}</b>
        </div>
        <div>
          <span>Services</span>
          {/* From the spans once loaded: the list entry may predate spans from other services. */}
          <b>{(spans.length ? Array.from(new Set(spans.map((s) => s.service))).sort() : trace.services).join(", ")}</b>
        </div>
        <button className="text-button" onClick={() => navigate(`/logs?trace=${trace.traceId}`)}>
          Logs of this trace <Icon name="arrow" size={15} />
        </button>
      </div>
      {interruptions.map((i) => (
        <div className="trace-interruption" role="alert" key={`${i.service}-${i.at}`}>
          <Icon name="alert" size={16} />
          <div>
            <b>{describeInterruption(i)} while this trace was in progress.</b>
            <p>
              Spans it hadn&apos;t finished, or hadn&apos;t sent yet, were lost: that&apos;s why the trace has no root span
              and may stop early.
            </p>
          </div>
          <button className="text-button" onClick={() => navigate(`/logs?service=${encodeURIComponent(i.service)}`)}>
            {i.service} logs <Icon name="arrow" size={15} />
          </button>
        </div>
      ))}
      {state.status === "loading" && <div className="empty">Loading spans…</div>}
      {state.status === "missing" && (
        <div className="empty">This trace has been dropped to make room for newer traces.</div>
      )}
      {state.status === "error" && <div className="empty">Could not load the spans: {state.message}</div>}
      {state.status === "ready" && (
        <div className="span-list">
          <div className="span-scale">
            {[0, 0.25, 0.5, 0.75, 1].map((fraction) => (
              <span key={fraction}>{formatDuration(total * fraction)}</span>
            ))}
          </div>
          {rows.map(({ span, depth, orphan }) => {
            const left = ((span.start - start) / total) * 100;
            const width = Math.max(0.4, (span.durationMs / total) * 100);
            return (
              <button
                className={`span-row${span.status === "error" ? " error" : ""}`}
                key={span.spanId}
                onClick={() => onSelectSpan(span, spans)}
                title={`${span.name} · ${span.service} · ${formatDuration(span.durationMs)}`}
              >
                <span className="span-name">
                  <i style={{ marginLeft: `${depth * 12}px` }} />
                  <span>
                    <b>{span.name || "(unnamed)"}</b>
                    <small>
                      {span.service} · {span.kind} · {formatDuration(span.durationMs)}
                      {orphan && " · parent not received"}
                    </small>
                  </span>
                  {span.status === "error" && <span className="trace-status error">ERROR</span>}
                </span>
                <span className="span-track">
                  <i style={{ left: `${left}%`, width: `${Math.min(width, 100 - left)}%` }} />
                </span>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

function formatAttributeValue(value: unknown): string {
  return typeof value === "string" ? value : JSON.stringify(value);
}

function AttributeList({ attributes }: { attributes: Record<string, unknown> }) {
  const entries = Object.entries(attributes).sort(([a], [b]) => a.localeCompare(b));
  if (entries.length === 0) return <b className="muted-value">None</b>;
  return (
    <div className="attribute-list">
      {entries.map(([key, value]) => (
        <div key={key}>
          <span>{key}</span>
          <code>{formatAttributeValue(value)}</code>
        </div>
      ))}
    </div>
  );
}

function SpanDetail({ span, spans }: { span: TraceSpan; spans: TraceSpan[] }) {
  const navigate = useNavigate();
  const parent = spans.find((s) => s.spanId === span.parentSpanId);
  let parentLabel: string;
  if (!span.parentSpanId) parentLabel = "— (root span)";
  else if (parent) parentLabel = `${parent.name} (${span.parentSpanId})`;
  else parentLabel = `${span.parentSpanId} (not received)`;

  return (
    <>
      <span className={`trace-status ${span.status === "error" ? "error" : "ok"}`}>{span.status.toUpperCase()}</span>
      <div className="detail-block">
        <label>Operation</label>
        <h3>{span.name || "(unnamed)"}</h3>
      </div>
      {span.statusMessage && (
        <div className="detail-block">
          <label>Status message</label>
          <code className="span-status-message">{span.statusMessage}</code>
        </div>
      )}
      <div className="details-grid">
        <div>
          <label>Service</label>
          <b>{span.service}</b>
        </div>
        <div>
          <label>Kind</label>
          <b>{capitalize(span.kind)}</b>
        </div>
        <div>
          <label>Duration</label>
          <b>{formatDuration(span.durationMs)}</b>
        </div>
        <div>
          <label>Started</label>
          <b>{new Date(span.start).toLocaleString()}</b>
        </div>
        <div>
          <label>Span ID</label>
          <code>{span.spanId}</code>
        </div>
        <div>
          <label>Parent span</label>
          <code>{parentLabel}</code>
        </div>
        {span.scope && (
          <div className="span-2">
            <label>Instrumentation</label>
            <code>{span.scope}</code>
          </div>
        )}
        <div className="span-2">
          <label>Trace ID</label>
          <code>{span.traceId}</code>
        </div>
      </div>
      <button className="text-button trace-logs-link" onClick={() => navigate(`/logs?trace=${span.traceId}`)}>
        Show the logs of this trace <Icon name="arrow" size={15} />
      </button>
      <div className="detail-block">
        <label>Attributes</label>
        <AttributeList attributes={span.attributes} />
      </div>
      {span.events.length > 0 && (
        <div className="detail-block">
          <label>Events</label>
          <div className="span-events">
            {span.events.map((event, i) => (
              <div key={i}>
                <div>
                  <b>{event.name}</b>
                  <small>+{formatDuration(Math.max(0, event.time - span.start))}</small>
                </div>
                {Object.keys(event.attributes).length > 0 && <AttributeList attributes={event.attributes} />}
              </div>
            ))}
          </div>
        </div>
      )}
      <div className="detail-block">
        <label>Resource (the process that reported the span)</label>
        <AttributeList attributes={span.resource} />
      </div>
    </>
  );
}
