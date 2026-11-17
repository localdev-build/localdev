import { useEffect, useMemo, useState } from "react";

import { Icon } from "@/components/icon";
import { PageHeading } from "@/components/page-heading";
import { SearchField } from "@/components/search-field";
import { SideDrawer } from "@/components/side-drawer";
import { StatusPill, type PillTone } from "@/components/status-pill";
import { processStatusLabel, processStatusTone } from "@/lib/process-status";
import { useServiceNames } from "@/hooks/use-project-data";
import { capitalize, formatDuration, formatIso, formatShortDate, formatClock } from "@/lib/format";
import type { ProcessStatus } from "@/models/models";
import { useProjectStore } from "@/stores/projectStore";

type SpanStatus = "ok" | "error";

interface MockSpan {
  id: string;
  traceId: string;
  parentId: string | null;
  depth: number;
  service: string;
  operation: string;
  startTime: number;
  duration: number;
  status: SpanStatus;
  attributes: Record<string, string>;
}

interface MockTrace {
  id: string;
  rootService: string;
  rootOperation: string;
  startTime: number;
  duration: number;
  spanCount: number;
  status: SpanStatus;
  spans: MockSpan[];
}

const SERVICE_POOL = [
  "api-gateway",
  "auth-service",
  "user-service",
  "order-service",
  "payment-service",
  "inventory-service",
  "notification-service",
  "search-service",
];

const HTTP_OPS = [
  "GET /api/users/:id",
  "POST /api/orders",
  "GET /api/products",
  "PUT /api/cart",
  "DELETE /api/session",
  "GET /api/search",
];

const DB_OPS = [
  "SELECT * FROM users",
  "INSERT INTO orders",
  "UPDATE inventory SET qty",
  "SELECT * FROM products WHERE id = ?",
  "DELETE FROM sessions",
];

const CACHE_OPS = ["redis.GET", "redis.SET", "cache.invalidate"];
const MQ_OPS = ["kafka.Publish", "kafka.Consume", "rabbitmq.Publish"];
const RPC_OPS = [
  "grpc.Call AuthService/Validate",
  "grpc.Call PaymentService/Charge",
  "grpc.Call InventoryService/Reserve",
];

const TRACE_COUNT = 60;

const STATUS_TABS: ReadonlyArray<{ key: "all" | SpanStatus; label: string }> = [
  { key: "all", label: "All traces" },
  { key: "ok", label: "OK" },
  { key: "error", label: "ERROR" },
];

function pick<T>(arr: T[]): T {
  return arr[Math.floor(Math.random() * arr.length)];
}

function randInt(min: number, max: number): number {
  return Math.floor(Math.random() * (max - min + 1)) + min;
}

function randFloat(min: number, max: number): number {
  return Math.random() * (max - min) + min;
}

function pickOperation(depth: number): string {
  if (depth === 0) return pick(HTTP_OPS);
  const kind = pick(["db", "cache", "mq", "rpc", "internal"]);
  switch (kind) {
    case "db":
      return pick(DB_OPS);
    case "cache":
      return pick(CACHE_OPS);
    case "mq":
      return pick(MQ_OPS);
    case "rpc":
      return pick(RPC_OPS);
    default:
      return "internal.process";
  }
}

let spanIdCounter = 0;

function makeSpan(
  traceId: string,
  parentId: string | null,
  depth: number,
  service: string,
  startTime: number,
  duration: number,
): MockSpan {
  spanIdCounter += 1;
  const isError = Math.random() < (depth === 0 ? 0.04 : 0.05);
  return {
    id: `span-${traceId}-${spanIdCounter}`,
    traceId,
    parentId,
    depth,
    service,
    operation: pickOperation(depth),
    startTime,
    duration,
    status: isError ? "error" : "ok",
    attributes: {
      "span.kind": depth === 0 ? "server" : pick(["client", "internal", "producer", "consumer"]),
      "net.peer.name": service,
      "thread.id": String(randInt(1, 24)),
    },
  };
}

function generateChildren(
  traceId: string,
  parentId: string,
  parentStart: number,
  parentDuration: number,
  depth: number,
  parentService: string,
  services: string[],
  out: MockSpan[],
) {
  if (depth >= 4 || parentDuration < 6) return;

  const maxChildren = Math.max(0, 3 - depth);
  const childCount = depth === 0 ? randInt(1, Math.max(2, maxChildren + 1)) : randInt(0, maxChildren);

  let cursor = parentStart + parentDuration * 0.05;
  const envelopeEnd = parentStart + parentDuration * 0.95;

  for (let i = 0; i < childCount; i++) {
    const remaining = envelopeEnd - cursor;
    if (remaining < 4) break;

    const duration = Math.max(2, remaining * randFloat(0.15, 0.6));
    const crossService = Math.random() < 0.35;
    const service = crossService ? pick(services) : parentService;

    const span = makeSpan(traceId, parentId, depth + 1, service, cursor, duration);
    out.push(span);

    generateChildren(traceId, span.id, cursor, duration, depth + 1, service, services, out);

    cursor += duration + parentDuration * 0.03;
  }
}

function generateMockTrace(services: string[], startTime: number): MockTrace {
  const traceId = Array.from({ length: 32 }, () => randInt(0, 15).toString(16)).join("");
  const rootService = pick(services);
  const rootDuration = randFloat(15, 2400);

  const rootSpan = makeSpan(traceId, null, 0, rootService, startTime, rootDuration);
  const spans: MockSpan[] = [rootSpan];
  generateChildren(traceId, rootSpan.id, startTime, rootDuration, 0, rootService, services, spans);

  const status: SpanStatus = spans.some((s) => s.status === "error") ? "error" : "ok";

  return {
    id: traceId,
    rootService,
    rootOperation: rootSpan.operation,
    startTime,
    duration: rootDuration,
    spanCount: spans.length,
    status,
    spans,
  };
}

function generateMockTraces(services: string[], count: number): MockTrace[] {
  const pool = services.length > 0 ? services : SERVICE_POOL;
  const now = Date.now();
  const traces: MockTrace[] = [];
  for (let i = 0; i < count; i++) {
    const startTime = now - randInt(0, 15 * 60 * 1000);
    traces.push(generateMockTrace(pool, startTime));
  }
  return traces.sort((a, b) => b.startTime - a.startTime);
}

// Depth-first flattening keeps parent/child rows adjacent, which reads better
// in a waterfall than a plain sort by start time.
function flattenSpans(spans: MockSpan[]): MockSpan[] {
  const byParent = new Map<string | null, MockSpan[]>();
  for (const span of spans) {
    const siblings = byParent.get(span.parentId) ?? [];
    siblings.push(span);
    byParent.set(span.parentId, siblings);
  }
  for (const siblings of byParent.values()) {
    siblings.sort((a, b) => a.startTime - b.startTime);
  }

  const result: MockSpan[] = [];
  function visit(parentId: string | null) {
    for (const span of byParent.get(parentId) ?? []) {
      result.push(span);
      visit(span.id);
    }
  }
  visit(null);
  return result;
}

function percentile(sortedValues: number[], p: number): number {
  if (sortedValues.length === 0) return 0;
  const index = Math.min(sortedValues.length - 1, Math.ceil((p / 100) * sortedValues.length) - 1);
  return sortedValues[Math.max(0, index)];
}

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

export default function TracesPage() {
  const projectServices = useServiceNames();
  const collectorStatus = useProjectStore((state) => state.status.collector.status);

  const [traces, setTraces] = useState<MockTrace[]>([]);
  const [searchQuery, setSearchQuery] = useState("");
  const [statusTab, setStatusTab] = useState<"all" | SpanStatus>("all");
  // null means "all services".
  const [serviceFilter, setServiceFilter] = useState<Set<string> | null>(null);
  const [showFilters, setShowFilters] = useState(false);
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [selectedSpan, setSelectedSpan] = useState<{ span: MockSpan; trace: MockTrace } | null>(null);

  function regenerate() {
    const generated = generateMockTraces(projectServices, TRACE_COUNT);
    setTraces(generated);
    setServiceFilter(null);
    setExpanded(new Set(generated.length > 0 ? [generated[0].id] : []));
    setSelectedSpan(null);
  }

  useEffect(() => {
    regenerate();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [projectServices]);

  const allServices = useMemo(() => {
    const services = new Set<string>();
    traces.forEach((t) => t.spans.forEach((s) => services.add(s.service)));
    return Array.from(services).sort();
  }, [traces]);

  function toggleService(service: string) {
    setServiceFilter((previous) => {
      const next = new Set(previous ?? allServices);
      if (next.has(service)) {
        next.delete(service);
      } else {
        next.add(service);
      }
      return allServices.every((name) => next.has(name)) ? null : next;
    });
  }

  function toggleTrace(id: string) {
    setExpanded((previous) => {
      const next = new Set(previous);
      if (next.has(id)) {
        next.delete(id);
      } else {
        next.add(id);
      }
      return next;
    });
  }

  const filteredTraces = useMemo(() => {
    const query = searchQuery.trim().toLowerCase();
    return traces.filter((trace) => {
      if (statusTab !== "all" && trace.status !== statusTab) return false;
      if (serviceFilter && !trace.spans.some((s) => serviceFilter.has(s.service))) return false;
      if (query) {
        return (
          trace.id.toLowerCase().includes(query) ||
          trace.rootOperation.toLowerCase().includes(query) ||
          trace.rootService.toLowerCase().includes(query)
        );
      }
      return true;
    });
  }, [traces, statusTab, serviceFilter, searchQuery]);

  const summary = useMemo(() => {
    const durations = filteredTraces.map((t) => t.duration).sort((a, b) => a - b);
    const total = filteredTraces.length;
    const errors = filteredTraces.filter((t) => t.status === "error").length;
    return {
      total,
      average: total ? durations.reduce((sum, d) => sum + d, 0) / total : 0,
      p95: percentile(durations, 95),
      errorRate: total ? (errors / total) * 100 : 0,
    };
  }, [filteredTraces]);

  const collector = collectorPill(collectorStatus);
  const activeFilterCount = serviceFilter ? serviceFilter.size : 0;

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
          <button className="button secondary" onClick={regenerate}>
            <Icon name="refresh" /> Refresh
          </button>
        </div>
      </PageHeading>
      <section className="panel traces-panel">
        <div className="toolbar">
          <SearchField
            value={searchQuery}
            onValueChange={setSearchQuery}
            placeholder="Search traces by operation, service, or trace ID…"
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
          <button
            className={`button secondary${showFilters ? " toggled" : ""}`}
            onClick={() => setShowFilters((value) => !value)}
            aria-expanded={showFilters}
          >
            <Icon name="filter" /> Filters
            {activeFilterCount > 0 && <span className="count">{activeFilterCount}</span>}
          </button>
        </div>
        {showFilters && (
          <div className="filter-bar">
            <div className="service-filters" aria-label="Filter traces by service">
              <span>Services</span>
              {allServices.length === 0 && <p>No services available</p>}
              {allServices.map((service) => {
                const active = !serviceFilter || serviceFilter.has(service);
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
            {serviceFilter && (
              <button className="text-button" onClick={() => setServiceFilter(null)}>
                Show all services
              </button>
            )}
          </div>
        )}
        <div className="trace-summary">
          <div>
            <span>Total traces</span>
            <b>{summary.total.toLocaleString()}</b>
          </div>
          <div>
            <span>Average duration</span>
            <b>{summary.total ? formatDuration(summary.average) : "—"}</b>
          </div>
          <div>
            <span>P95 duration</span>
            <b>{summary.total ? formatDuration(summary.p95) : "—"}</b>
          </div>
          <div>
            <span>Error rate</span>
            <b>{summary.total ? `${summary.errorRate.toFixed(1)}%` : "—"}</b>
          </div>
        </div>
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
          {filteredTraces.map((trace) => {
            const isExpanded = expanded.has(trace.id);
            return (
              <div className={`trace-entry${isExpanded ? " expanded" : ""}`} key={trace.id}>
                <button className="trace-row" onClick={() => toggleTrace(trace.id)} aria-expanded={isExpanded}>
                  <span className="trace-operation">
                    <b>{trace.rootOperation}</b>
                    <code>{trace.id}</code>
                  </span>
                  <span className="service-tag">{trace.rootService}</span>
                  <span className={`trace-status ${trace.status}`}>{trace.status.toUpperCase()}</span>
                  <span>{trace.spanCount}</span>
                  <span className="trace-duration">{formatDuration(trace.duration)}</span>
                  <code>{formatClock(trace.startTime)}</code>
                  <span className="trace-toggle">
                    <Icon name="chevron" size={15} />
                  </span>
                </button>
                {isExpanded && (
                  <TraceDetail trace={trace} onSelectSpan={(span) => setSelectedSpan({ span, trace })} />
                )}
              </div>
            );
          })}
          {filteredTraces.length === 0 && (
            <div className="empty">No traces match your current search or filters.</div>
          )}
        </div>
      </section>
      <SideDrawer
        open={selectedSpan !== null}
        onClose={() => setSelectedSpan(null)}
        label="Span details"
        title={selectedSpan?.span.operation ?? ""}
      >
        {selectedSpan && <SpanDetail span={selectedSpan.span} trace={selectedSpan.trace} />}
      </SideDrawer>
    </div>
  );
}

function TraceDetail({ trace, onSelectSpan }: { trace: MockTrace; onSelectSpan: (span: MockSpan) => void }) {
  const orderedSpans = useMemo(() => flattenSpans(trace.spans), [trace]);
  return (
    <div className="trace-detail">
      <div className="trace-meta">
        <div>
          <span>Trace ID</span>
          <code>{trace.id}</code>
        </div>
        <div>
          <span>Started</span>
          <b>
            {formatShortDate(trace.startTime)} · {formatClock(trace.startTime)}
          </b>
        </div>
        <div>
          <span>Total duration</span>
          <b>{formatDuration(trace.duration)}</b>
        </div>
      </div>
      <div className="span-list">
        <div className="span-scale">
          {[0, 0.25, 0.5, 0.75, 1].map((fraction) => (
            <span key={fraction}>{formatDuration(trace.duration * fraction)}</span>
          ))}
        </div>
        {orderedSpans.map((span) => {
          const left = ((span.startTime - trace.startTime) / trace.duration) * 100;
          const width = Math.max(0.6, (span.duration / trace.duration) * 100);
          return (
            <button
              className={`span-row${span.status === "error" ? " error" : ""}`}
              key={span.id}
              onClick={() => onSelectSpan(span)}
              title={`${span.operation} · ${formatDuration(span.duration)}`}
            >
              <span className="span-name">
                <i style={{ marginLeft: `${span.depth * 10}px` }} />
                <span>
                  <b>{span.operation}</b>
                  <small>
                    {span.service} · {formatDuration(span.duration)}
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
    </div>
  );
}

function SpanDetail({ span, trace }: { span: MockSpan; trace: MockTrace }) {
  return (
    <>
      <span className={`trace-status ${span.status}`}>{span.status.toUpperCase()}</span>
      <div className="detail-block">
        <label>Operation</label>
        <h3>{span.operation}</h3>
      </div>
      <div className="details-grid">
        <div>
          <label>Service</label>
          <b>{span.service}</b>
        </div>
        <div>
          <label>Duration</label>
          <b>{formatDuration(span.duration)}</b>
        </div>
        <div>
          <label>Start time</label>
          <b>{formatIso(span.startTime)}</b>
        </div>
        <div>
          <label>Kind</label>
          <b>{capitalize(span.attributes["span.kind"] ?? "unknown")}</b>
        </div>
        <div>
          <label>Span ID</label>
          <code>{span.id}</code>
        </div>
        <div>
          <label>Parent span ID</label>
          <code>{span.parentId ?? "— (root span)"}</code>
        </div>
      </div>
      <div className="detail-block">
        <label>Attributes</label>
        <div className="attribute-list">
          {Object.entries(span.attributes).map(([key, value]) => (
            <div key={key}>
              <span>{key}</span>
              <code>{value}</code>
            </div>
          ))}
        </div>
      </div>
      <div className="detail-block">
        <label>Trace ID</label>
        <code className="mono" style={{ fontSize: 11, wordBreak: "break-all" }}>
          {trace.id}
        </code>
      </div>
    </>
  );
}
