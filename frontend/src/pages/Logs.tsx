import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router";
import { toast } from "sonner";

import { Icon } from "@/components/icon";
import { PageHeading } from "@/components/page-heading";
import { SearchField } from "@/components/search-field";
import { SelectField } from "@/components/select-field";
import { SideDrawer } from "@/components/side-drawer";
import { StatusPill } from "@/components/status-pill";
import { ListLogs, ListLogsOpts, APIError } from "@/api/api";
import { useServiceNames } from "@/hooks/use-project-data";
import { formatClock, formatIso, formatShortDate } from "@/lib/format";
import type { Log } from "@/models/models";

// How far back the first fetch reaches when the page is opened.
const INITIAL_LOOKBACK_MS = 15 * 60 * 1000;
// Each poll re-reads a little of the previous window so logs that reach the
// backend late (the collector exports in batches) are not missed. Duplicates
// are dropped by ID.
const POLL_OVERLAP_MS = 10 * 1000;
// Upper bound on logs kept in memory/rendered; the oldest are dropped first.
const MAX_LOGS = 2000;

const REFRESH_OPTIONS = [
  { value: "-1", label: "No refresh" },
  { value: "1", label: "Every 1s" },
  { value: "5", label: "Every 5s" },
  { value: "10", label: "Every 10s" },
  { value: "15", label: "Every 15s" },
  { value: "30", label: "Every 30s" },
  { value: "60", label: "Every 1m" },
] as const;
type RefreshValue = (typeof REFRESH_OPTIONS)[number]["value"];

const LEVEL_TABS: ReadonlyArray<{ key: string; label: string; levels: readonly string[] | null }> = [
  { key: "all", label: "All logs", levels: null },
  { key: "debug", label: "DEBUG", levels: ["trace", "debug"] },
  { key: "info", label: "INFO", levels: ["info"] },
  { key: "warn", label: "WARN", levels: ["warn"] },
  { key: "error", label: "ERROR", levels: ["error", "fatal"] },
];

function mergeLogs(previous: Log[], incoming: Log[]): Log[] {
  const seen = new Set(previous.map((log) => log.id));
  const fresh = incoming.filter((log) => {
    if (seen.has(log.id)) return false;
    seen.add(log.id);
    return true;
  });
  if (fresh.length === 0) return previous;
  // Newest first. The sort is stable, so entries with the same timestamp keep
  // their order with the freshly fetched ones ahead of older ones.
  return [...fresh, ...previous]
    .sort((a, b) => (b.time || 0) - (a.time || 0))
    .slice(0, MAX_LOGS);
}

function rawEvent(log: Log): string {
  return JSON.stringify(
    {
      id: log.id,
      timestamp: log.timestamp,
      level: log.level,
      service: log.service,
      message: log.message,
      ...(log.traceId ? { trace_id: log.traceId } : {}),
      ...(log.spanId ? { span_id: log.spanId } : {}),
      ...(log.attributes && log.attributes.size > 0
        ? { attributes: Object.fromEntries(log.attributes) }
        : {}),
    },
    null,
    2,
  );
}

export default function LogsPage() {
  const [searchParams] = useSearchParams();
  const initialService = searchParams.get("service");

  const [autoPull, setAutoPull] = useState(true);
  const [refresh, setRefresh] = useState<RefreshValue>("5");
  const [logs, setLogs] = useState<Log[]>([]);
  const [initialLoading, setInitialLoading] = useState(true);
  const [searchQuery, setSearchQuery] = useState("");
  const [levelTab, setLevelTab] = useState("all");
  // null means "all services"; otherwise only logs from these services are shown.
  const [serviceFilter, setServiceFilter] = useState<Set<string> | null>(() =>
    initialService ? new Set([initialService]) : null,
  );
  const [showFilters, setShowFilters] = useState(!!initialService);
  const [selectedLog, setSelectedLog] = useState<Log | null>(null);
  const lastUntilRef = useRef<number | null>(null);

  const serviceNames = useServiceNames();
  const refreshSeconds = Number(refresh);
  const live = autoPull && refreshSeconds > 0;

  const fetchLogs = useCallback(async () => {
    const until = Date.now();
    const from =
      lastUntilRef.current != null
        ? lastUntilRef.current - POLL_OVERLAP_MS
        : until - INITIAL_LOOKBACK_MS;
    const opts = new ListLogsOpts();
    opts.from = new Date(from);
    opts.until = new Date(until);

    try {
      const response = await ListLogs(opts);
      if (response instanceof APIError) {
        toast.error("Failed to fetch logs", { id: "logs-fetch-error", description: response.message });
        return;
      }
      lastUntilRef.current = Math.max(lastUntilRef.current ?? 0, until);
      setLogs((previous) => mergeLogs(previous, response.logs));
    } catch (error) {
      toast.error("Failed to fetch logs", {
        id: "logs-fetch-error",
        description: error instanceof Error ? error.message : "The collector may be unreachable.",
      });
    } finally {
      setInitialLoading(false);
    }
  }, []);

  // Initial load, regardless of the live tail setting.
  useEffect(() => {
    fetchLogs();
  }, [fetchLogs]);

  // Live tail.
  useEffect(() => {
    if (!live) return;
    const id = window.setInterval(fetchLogs, refreshSeconds * 1000);
    return () => window.clearInterval(id);
  }, [live, refreshSeconds, fetchLogs]);

  // Services known from the project plus any that only appear in the logs.
  const allServices = useMemo(() => {
    const result = new Set(serviceNames);
    for (const log of logs) if (log.service) result.add(log.service);
    if (initialService) result.add(initialService);
    return Array.from(result);
  }, [serviceNames, logs, initialService]);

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

  const searchedLogs = useMemo(() => {
    const query = searchQuery.trim().toLowerCase();
    return logs.filter((log) => {
      if (serviceFilter && !serviceFilter.has(log.service)) return false;
      if (!query) return true;
      return (
        log.message.toLowerCase().includes(query) ||
        log.service.toLowerCase().includes(query) ||
        log.traceId?.includes(query) ||
        log.spanId?.includes(query)
      );
    });
  }, [logs, serviceFilter, searchQuery]);

  const levelCounts = useMemo(() => {
    const counts: Record<string, number> = {};
    for (const tab of LEVEL_TABS) {
      counts[tab.key] = tab.levels
        ? searchedLogs.filter((log) => tab.levels!.includes(log.level)).length
        : searchedLogs.length;
    }
    return counts;
  }, [searchedLogs]);

  const filteredLogs = useMemo(() => {
    const tab = LEVEL_TABS.find((t) => t.key === levelTab);
    if (!tab?.levels) return searchedLogs;
    return searchedLogs.filter((log) => tab.levels!.includes(log.level));
  }, [searchedLogs, levelTab]);

  async function copyToClipboard(text: string, what: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast.success(`Copied ${what} to clipboard`);
    } catch {
      toast.error("Could not copy to clipboard");
    }
  }

  function showTraceLogs(traceId: string) {
    setServiceFilter(null);
    setLevelTab("all");
    setSearchQuery(traceId);
    setSelectedLog(null);
  }

  const activeFilterCount = serviceFilter ? serviceFilter.size : 0;

  return (
    <div className="page logs-page">
      <PageHeading
        compact
        eyebrow="Observability"
        title="Logs"
        description="Stream and inspect output from every service."
      >
        <div className="header-actions">
          <StatusPill tone={live ? "success" : "neutral"}>{live ? "Live tail" : "Paused"}</StatusPill>
          <SelectField label="Refresh interval" value={refresh} options={REFRESH_OPTIONS} onChange={setRefresh} />
          <button
            className="button secondary"
            onClick={() => setAutoPull((value) => !value)}
            disabled={refreshSeconds <= 0}
          >
            <Icon name={autoPull ? "stop" : "play"} size={15} />
            {autoPull ? "Pause" : "Resume"}
          </button>
          <button className="button secondary" onClick={fetchLogs} disabled={live}>
            <Icon name="refresh" /> Refresh
          </button>
        </div>
      </PageHeading>
      <section className="panel logs-panel">
        <div className="toolbar">
          <SearchField
            value={searchQuery}
            onValueChange={setSearchQuery}
            placeholder="Search logs by message, service or trace ID…"
            aria-label="Search logs"
          />
          <div className="level-tabs" role="tablist" aria-label="Log level">
            {LEVEL_TABS.map((tab) => (
              <button
                key={tab.key}
                role="tab"
                aria-selected={levelTab === tab.key}
                className={levelTab === tab.key ? "active" : ""}
                onClick={() => setLevelTab(tab.key)}
              >
                {tab.label}
                <span>{levelCounts[tab.key]}</span>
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
            <div className="service-filters" aria-label="Filter logs by service">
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
        <div className="log-table">
          <div className="log-row log-labels">
            <span>Timestamp</span>
            <span>Level</span>
            <span>Service</span>
            <span>Message</span>
          </div>
          {initialLoading && logs.length === 0
            ? Array.from({ length: 8 }, (_, i) => (
                <div className="skeleton-row" key={i} style={{ opacity: 1 - i * 0.09 }}>
                  <span className="skeleton" style={{ flex: "0 0 140px" }} />
                  <span className="skeleton" style={{ flex: "0 0 60px" }} />
                  <span className="skeleton" style={{ flex: "0 0 120px" }} />
                  <span className="skeleton" />
                </div>
              ))
            : filteredLogs.map((log) => (
                <button className="log-row" key={log.id} onClick={() => setSelectedLog(log)}>
                  <code>
                    {formatClock(log.time)}
                    <small>{formatShortDate(log.time) || log.timestamp}</small>
                  </code>
                  <span>
                    <span className={`level ${log.level}`}>{log.level.toUpperCase()}</span>
                  </span>
                  <span className="service-tag">{log.service}</span>
                  <span className="message">
                    <b>{log.message}</b>
                  </span>
                </button>
              ))}
          {!initialLoading && filteredLogs.length === 0 && (
            <div className="empty">
              {logs.length === 0
                ? "No logs yet. Start your services to see logs appear here."
                : "No logs match your current search or filters."}
            </div>
          )}
        </div>
      </section>
      <SideDrawer
        open={selectedLog !== null}
        onClose={() => setSelectedLog(null)}
        label="Log details"
        title={selectedLog?.id ?? ""}
      >
        {selectedLog && (
          <>
            <span className={`level ${selectedLog.level}`}>{selectedLog.level.toUpperCase()}</span>
            <div className="detail-block">
              <label>Message</label>
              <h3>{selectedLog.message}</h3>
            </div>
            <div className="details-grid">
              <div>
                <label>Timestamp</label>
                <b>{formatIso(selectedLog.time)}</b>
              </div>
              <div>
                <label>Local time</label>
                <b>
                  {Number.isFinite(selectedLog.time)
                    ? new Date(selectedLog.time).toLocaleString()
                    : selectedLog.timestamp}
                </b>
              </div>
              <div>
                <label>Service</label>
                <b>{selectedLog.service}</b>
              </div>
              <div>
                <label>Log ID</label>
                <code>{selectedLog.id}</code>
              </div>
              {selectedLog.traceId ? (
                <div className="span-2">
                  <label>Trace ID</label>
                  <div className="id-value">
                    <code>{selectedLog.traceId}</code>
                    <button
                      className="icon-button"
                      onClick={() => copyToClipboard(selectedLog.traceId!, "trace ID")}
                      aria-label="Copy trace ID"
                      title="Copy"
                    >
                      <Icon name="copy" size={14} />
                    </button>
                  </div>
                </div>
              ) : (
                <div className="span-2">
                  <label>Trace ID</label>
                  <b className="muted-value">Not recorded within a trace</b>
                </div>
              )}
              {selectedLog.spanId && (
                <div className="span-2">
                  <label>Span ID</label>
                  <div className="id-value">
                    <code>{selectedLog.spanId}</code>
                    <button
                      className="icon-button"
                      onClick={() => copyToClipboard(selectedLog.spanId!, "span ID")}
                      aria-label="Copy span ID"
                      title="Copy"
                    >
                      <Icon name="copy" size={14} />
                    </button>
                  </div>
                </div>
              )}
            </div>
            {selectedLog.traceId && (
              <button
                className="text-button trace-logs-link"
                onClick={() => showTraceLogs(selectedLog.traceId!)}
              >
                Show all logs in this trace <Icon name="arrow" size={15} />
              </button>
            )}
            {selectedLog.attributes && selectedLog.attributes.size > 0 && (
              <div className="detail-block">
                <label>Attributes</label>
                <div className="attribute-list">
                  {Array.from(selectedLog.attributes.entries()).map(([key, value]) => (
                    <div key={key}>
                      <span>{key}</span>
                      <code>{value}</code>
                    </div>
                  ))}
                </div>
              </div>
            )}
            <div className="detail-block code-block">
              <label>Raw event</label>
              <pre>{rawEvent(selectedLog)}</pre>
              <button
                className="icon-button"
                onClick={() => copyToClipboard(rawEvent(selectedLog), "raw event")}
                aria-label="Copy raw event"
                title="Copy"
              >
                <Icon name="copy" />
              </button>
            </div>
          </>
        )}
      </SideDrawer>
    </div>
  );
}
