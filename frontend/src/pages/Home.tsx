import { useEffect, useMemo, useState } from "react";
import { useNavigate } from "react-router";

import { Icon, type IconName } from "@/components/icon";
import { PageHeading } from "@/components/page-heading";
import { StatusPill, type PillTone } from "@/components/status-pill";
import { ListLogs, ListLogsOpts, APIError } from "@/api/api";
import { useNow } from "@/hooks/use-project-data";
import { capitalize, formatClock, formatUptime, isSameDay, pluralize } from "@/lib/format";
import type { CollectorStatus, Log } from "@/models/models";
import { useProjectStore } from "@/stores/projectStore";

const ACTIVITY_WINDOW_MS = 15 * 60 * 1000;
const ACTIVITY_POLL_MS = 10 * 1000;
const ACTIVITY_LIMIT = 4;

const QUICK_ACTIONS: ReadonlyArray<{ to: string; icon: IconName; title: string; description: string }> = [
  { to: "/logs", icon: "logs", title: "Explore logs", description: "Search across all services" },
  { to: "/metrics", icon: "metrics", title: "View metrics", description: "Inspect live performance" },
  { to: "/traces", icon: "traces", title: "Explore traces", description: "Analyze request lifecycles" },
  {
    to: "/project",
    icon: "project",
    title: "Project configuration",
    description: "Manage environment settings",
  },
];

function collectorTone(status: CollectorStatus | undefined): PillTone {
  switch (status) {
    case "running":
      return "success";
    case "crashed":
    case "invalid":
      return "danger";
    case "stopped":
      return "warning";
    default:
      return "neutral";
  }
}

function eventIcon(level: string): string {
  if (level === "error" || level === "fatal") return "!";
  if (level === "warn") return "↗";
  return "✓";
}

export default function HomePage() {
  const navigate = useNavigate();
  const project = useProjectStore((state) => state.project);
  const loaded = useProjectStore((state) => state.loaded);
  const error = useProjectStore((state) => state.error);
  const now = useNow(1000);
  const [serviceQuery, setServiceQuery] = useState("");

  const services = useMemo(() => Array.from(project.binaries.values()), [project.binaries]);
  const visibleServices = useMemo(() => {
    const query = serviceQuery.trim().toLowerCase();
    if (!query) return services;
    return services.filter((service) =>
      `${service.name} ${service.commandLine}`.toLowerCase().includes(query),
    );
  }, [services, serviceQuery]);

  const recentActivity = useRecentActivity();

  const showSkeleton = !loaded && !error;
  const runningCount = services.length;
  const startedAt = project.startedAt;
  const uptime = startedAt ? formatUptime(now - startedAt.getTime()) : "—";
  const startedLabel = startedAt
    ? isSameDay(startedAt, new Date(now))
      ? `Started today at ${startedAt.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" })}`
      : `Started ${startedAt.toLocaleString()}`
    : "Start time unavailable";
  const collector = project.collectorConfig;
  const collectorStatus = collector?.status;
  const grpcPort = collector?.env.get("GRPC_RECEIVER_PORT");
  const httpPort = collector?.env.get("HTTP_RECEIVER_PORT");

  const heading: { tone: PillTone; label: string } = error
    ? { tone: "danger", label: "Backend unreachable" }
    : showSkeleton
      ? { tone: "neutral", label: "Connecting…" }
      : runningCount > 0
        ? { tone: "success", label: "All services operational" }
        : { tone: "neutral", label: "No services running" };

  return (
    <div className="page">
      <PageHeading
        eyebrow="Workspace overview"
        title="Local development dashboard"
        description="Monitor and manage your local development environment."
      >
        <StatusPill tone={heading.tone}>{heading.label}</StatusPill>
      </PageHeading>

      <div className="stats-grid">
        <article className="stat-card accent-stat">
          <div className="stat-top">
            <span>Running services</span>
            <Icon name="activity" />
          </div>
          {showSkeleton ? (
            <StatSkeleton />
          ) : (
            <>
              <strong>{loaded ? runningCount : "—"}</strong>
              <p>
                {!loaded
                  ? "Project information unavailable"
                  : runningCount === 0
                    ? "No services running"
                    : "Active services in this project"}
              </p>
              {loaded && (
                <div className="stat-foot">
                  <span>Shared environment</span>
                  <b className="neutral">{pluralize(project.environment.size, "variable")}</b>
                </div>
              )}
            </>
          )}
        </article>
        <article className="stat-card">
          <div className="stat-top">
            <span>Project uptime</span>
            <Icon name="clock" />
          </div>
          {showSkeleton ? (
            <StatSkeleton />
          ) : (
            <>
              <strong>{uptime}</strong>
              <p>{startedLabel}</p>
              <div className="stat-foot">
                <span>Backend</span>
                <b className={error ? "danger" : undefined}>{error ? "Unreachable" : "Connected"}</b>
              </div>
            </>
          )}
        </article>
        <article className="stat-card">
          <div className="stat-top">
            <span>Collector</span>
            <Icon name="server" />
          </div>
          {showSkeleton ? (
            <StatSkeleton />
          ) : (
            <>
              <strong className={`status-value ${collectorTone(collectorStatus)}`}>
                {collectorStatus && collectorStatus !== "unknown" ? capitalize(collectorStatus) : "Unknown"}
              </strong>
              <p>OpenTelemetry collector for logs, metrics and traces</p>
              {(grpcPort || httpPort) && (
                <div className="stat-foot">
                  <span>Receivers</span>
                  <b className="neutral">
                    {[grpcPort && `gRPC :${grpcPort}`, httpPort && `HTTP :${httpPort}`]
                      .filter(Boolean)
                      .join(" · ")}
                  </b>
                </div>
              )}
            </>
          )}
        </article>
      </div>

      <section className="panel services-panel">
        <div className="panel-head">
          <div>
            <h2>Services</h2>
            <p>
              {loaded ? `${pluralize(services.length, "service")} configured` : "Unavailable"} · Commands
              and environment
            </p>
          </div>
          <div className="service-actions">
            <label className="inline-search">
              <Icon name="search" size={15} />
              <input
                value={serviceQuery}
                onChange={(event) => setServiceQuery(event.target.value)}
                placeholder="Find a service…"
                aria-label="Find a service"
              />
            </label>
            <button className="text-button" onClick={() => navigate("/project/services")}>
              Manage <Icon name="arrow" size={15} />
            </button>
          </div>
        </div>
        <div className="service-table">
          <div className="svc-row svc-labels">
            <span>Service</span>
            <span>Status</span>
            <span>Command</span>
            <span>Variables</span>
            <span />
          </div>
          {showSkeleton &&
            [0, 1, 2].map((i) => (
              <div className="skeleton-row" key={i}>
                <span className="skeleton" />
                <span className="skeleton" />
                <span className="skeleton" />
              </div>
            ))}
          {!showSkeleton &&
            visibleServices.map((service) => (
              <div className="svc-row" key={service.name}>
                <span className="service-name">
                  <span className="service-icon">
                    <Icon name="terminal" size={15} />
                  </span>
                  <span>
                    <b>{service.name}</b>
                  </span>
                </span>
                <span>
                  <StatusPill tone="success">Running</StatusPill>
                </span>
                <code className="svc-command" title={service.commandLine}>
                  {service.commandLine || "—"}
                </code>
                <span>{service.environment.size}</span>
                <button
                  className="row-action"
                  onClick={() => navigate(`/logs?service=${encodeURIComponent(service.name)}`)}
                  aria-label={`View ${service.name} logs`}
                  title="View logs"
                >
                  <Icon name="chevron" />
                </button>
              </div>
            ))}
          {!showSkeleton && services.length === 0 && (
            <div className="empty">
              {error
                ? "Could not load services from the Localdev backend."
                : "No services configured. Services appear here once they are defined in your Projectfile."}
            </div>
          )}
          {!showSkeleton && services.length > 0 && visibleServices.length === 0 && (
            <div className="empty">No services match this search.</div>
          )}
        </div>
      </section>

      <div className="lower-grid">
        <section className="panel">
          <div className="panel-head">
            <div>
              <h2>Recent activity</h2>
              <p>Latest log events from your workspace</p>
            </div>
            <button className="icon-button" onClick={() => navigate("/logs")} aria-label="Open logs">
              <Icon name="arrow" />
            </button>
          </div>
          <div className="activity-list">
            {recentActivity.state === "loading" &&
              [0, 1, 2].map((i) => (
                <div className="activity-row" key={i}>
                  <span className="skeleton" style={{ width: 24, height: 24, borderRadius: "50%" }} />
                  <div style={{ flex: 1 }}>
                    <span className="skeleton" style={{ width: "60%" }} />
                    <span className="skeleton" style={{ width: "30%", marginTop: 6, height: 8 }} />
                  </div>
                </div>
              ))}
            {recentActivity.state === "error" && (
              <div className="empty compact">Could not load recent activity.</div>
            )}
            {recentActivity.state === "ready" && recentActivity.logs.length === 0 && (
              <div className="empty compact">No log events in the last 15 minutes.</div>
            )}
            {recentActivity.state === "ready" &&
              recentActivity.logs.map((log) => (
                <div className="activity-row" key={log.id}>
                  <span className={`event-icon ${log.level}`} aria-label={log.level}>
                    {eventIcon(log.level)}
                  </span>
                  <div>
                    <b title={log.message}>{log.message}</b>
                    <p>
                      {log.service} · {formatClock(log.time)}
                    </p>
                  </div>
                </div>
              ))}
          </div>
        </section>
        <section className="panel quick-panel">
          <div className="panel-head">
            <div>
              <h2>Quick actions</h2>
              <p>Jump into your workflow</p>
            </div>
          </div>
          {QUICK_ACTIONS.map((action) => (
            <button key={action.to} onClick={() => navigate(action.to)}>
              <Icon name={action.icon} />
              <span>
                <b>{action.title}</b>
                <small>{action.description}</small>
              </span>
              <Icon name="chevron" />
            </button>
          ))}
        </section>
      </div>
    </div>
  );
}

function StatSkeleton() {
  return (
    <>
      <span className="skeleton" style={{ width: 70, height: 26, marginTop: 22 }} />
      <span className="skeleton" style={{ width: "55%", marginTop: 10 }} />
    </>
  );
}

type RecentActivity =
  | { state: "loading" }
  | { state: "error" }
  | { state: "ready"; logs: Log[] };

// Polls the most recent log events so the overview shows live activity.
function useRecentActivity(): RecentActivity {
  const [activity, setActivity] = useState<RecentActivity>({ state: "loading" });

  useEffect(() => {
    let cancelled = false;

    async function load() {
      const opts = new ListLogsOpts();
      const until = new Date();
      opts.from = new Date(until.getTime() - ACTIVITY_WINDOW_MS);
      opts.until = until;
      try {
        const response = await ListLogs(opts);
        if (cancelled) return;
        if (response instanceof APIError) {
          setActivity((prev) => (prev.state === "ready" ? prev : { state: "error" }));
          return;
        }
        const logs = [...response.logs]
          .sort((a, b) => (b.time || 0) - (a.time || 0))
          .slice(0, ACTIVITY_LIMIT);
        setActivity({ state: "ready", logs });
      } catch {
        if (!cancelled) setActivity((prev) => (prev.state === "ready" ? prev : { state: "error" }));
      }
    }

    load();
    const id = window.setInterval(load, ACTIVITY_POLL_MS);
    return () => {
      cancelled = true;
      window.clearInterval(id);
    };
  }, []);

  return activity;
}
