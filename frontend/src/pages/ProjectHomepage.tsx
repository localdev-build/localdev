import { useEffect, useMemo, useState, type ReactNode } from "react";
import { NavLink, useSearchParams } from "react-router";

import { Icon } from "@/components/icon";
import { PageHeading } from "@/components/page-heading";
import { ProcessStatusPill } from "@/components/process-status-pill";
import { EnvVariablesEditor } from "@/components/ui/env-variables-editor";
import { useNow } from "@/hooks/use-project-data";
import { formatDateTime, formatUptime, pluralize } from "@/lib/format";
import type { Binary, CollectorConfig, ProcessState } from "@/models/models";
import { useProjectStore, useServiceState } from "@/stores/projectStore";

export type ProjectSection = "overview" | "services" | "environment" | "collector";

const SECTIONS: ReadonlyArray<{ key: ProjectSection; label: string; to: string }> = [
  { key: "overview", label: "Overview", to: "/project" },
  { key: "services", label: "Services", to: "/project/services" },
  { key: "environment", label: "Environment", to: "/project/environment" },
  { key: "collector", label: "Collector", to: "/project/collector" },
];

export default function ProjectHomepage({ section }: { section: ProjectSection }) {
  const project = useProjectStore((state) => state.project);
  const loaded = useProjectStore((state) => state.loaded);
  const error = useProjectStore((state) => state.error);
  const services = useMemo(() => Array.from(project.binaries.values()), [project.binaries]);

  let content: ReactNode;
  if (!loaded) {
    content = (
      <section className="panel settings-section">
        <div className="panel-empty">
          {error ? "Could not load the project from the Localdev backend." : "Loading project…"}
        </div>
      </section>
    );
  } else if (section === "overview") {
    content = <OverviewSection services={services} />;
  } else if (section === "services") {
    content = <ServicesSection services={services} />;
  } else if (section === "environment") {
    content = <EnvironmentSection />;
  } else {
    content = <CollectorSection collector={project.collectorConfig} />;
  }

  return (
    <div className="page">
      <PageHeading
        compact
        eyebrow="Workspace settings"
        title="Project configuration"
        description="Inspect the services, environment and collector defined in your Projectfile."
      />
      <div className="settings-layout">
        <nav className="settings-nav" aria-label="Project sections">
          {SECTIONS.map((item) => (
            <NavLink key={item.key} to={item.to} end>
              {item.label}
              <Icon name="chevron" />
            </NavLink>
          ))}
        </nav>
        <div className="settings-content">{content}</div>
      </div>
    </div>
  );
}

function Field({ label, children, full = false, mono = false }: { label: string; children: ReactNode; full?: boolean; mono?: boolean }) {
  return (
    <div className={`field${full ? " full" : ""}`}>
      <span>{label}</span>
      <div className={`field-value${mono ? " mono" : ""}`}>{children}</div>
    </div>
  );
}

function OverviewSection({ services }: { services: Binary[] }) {
  const project = useProjectStore((state) => state.project);
  const collectorState = useProjectStore((state) => state.status.collector);
  const startedAt = project.startedAt;

  return (
    <>
      <section className="panel settings-section">
        <div className="panel-head">
          <div>
            <h2>Overview</h2>
            <p>General information about the current project.</p>
          </div>
        </div>
        <div className="form-grid">
          <Field label="Started at">{formatDateTime(startedAt)}</Field>
          <Field label="Uptime">
            <Uptime startedAt={startedAt} />
          </Field>
          <Field label="Services">{services.length}</Field>
          <Field label="Collector status">
            <ProcessStatusPill state={collectorState} />
          </Field>
          <Field label="Shared environment" full>
            {pluralize(project.environment.size, "variable")} applied to every service
          </Field>
        </div>
      </section>
      <ServiceList services={services} title="Service configuration" description="Commands and environment variables for local services." openFirst />
    </>
  );
}

function Uptime({ startedAt }: { startedAt: Date | undefined }) {
  const now = useNow(1000);
  return <>{startedAt ? formatUptime(now - startedAt.getTime()) : "—"}</>;
}

function ServicesSection({ services }: { services: Binary[] }) {
  const [searchParams] = useSearchParams();
  const [query, setQuery] = useState("");
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return services;
    return services.filter((service) => service.name.toLowerCase().includes(q));
  }, [services, query]);

  return (
    <ServiceList
      services={filtered}
      title="Services"
      description={`${pluralize(services.length, "service")} defined in this project.`}
      openService={searchParams.get("service")}
      search={
        <label className="inline-search">
          <Icon name="search" size={15} />
          <input
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="Search services…"
            aria-label="Search services"
          />
        </label>
      }
      emptyMessage={services.length === 0 ? undefined : "No services match this search."}
    />
  );
}

function ServiceList({
  services,
  title,
  description,
  search,
  openFirst = false,
  openService = null,
  emptyMessage,
}: {
  services: Binary[];
  title: string;
  description: string;
  search?: ReactNode;
  openFirst?: boolean;
  openService?: string | null;
  emptyMessage?: string;
}) {
  return (
    <section className="panel settings-section">
      <div className="panel-head">
        <div>
          <h2>{title}</h2>
          <p>{description}</p>
        </div>
        {search}
      </div>
      {services.map((service, index) => (
        <ServiceDetails
          key={service.name}
          service={service}
          defaultOpen={openService ? service.name === openService : openFirst && index === 0}
        />
      ))}
      {services.length === 0 && (
        <div className="panel-empty">{emptyMessage ?? "No services found in this project."}</div>
      )}
    </section>
  );
}

function ServiceDetails({ service, defaultOpen }: { service: Binary; defaultOpen: boolean }) {
  const state = useServiceState(service.name);
  // Environment edits are kept locally; the backend does not expose an update API yet.
  const [envVariables, setEnvVariables] = useState<Map<string, string>>(service.environment);
  useEffect(() => {
    setEnvVariables(service.environment);
  }, [service.environment]);

  return (
    <details open={defaultOpen}>
      <summary>
        <span className="service-icon">
          <Icon name="terminal" />
        </span>
        <span>
          <b>{service.name}</b>
          <small>{service.commandLine || "No command configured"}</small>
        </span>
        <ProcessStatusPill state={state} />
        <Icon name="chevron" />
      </summary>
      <div className="service-config">
        <div className="form-grid">
          <Field label="Command" full mono>
            {service.commandLine || "—"}
          </Field>
          {service.binaryPath && (
            <Field label="Binary path" full mono>
              {service.binaryPath}
            </Field>
          )}
          <ProcessFields state={state} />
        </div>
        <EnvVariablesEditor variables={envVariables} onChange={setEnvVariables} />
      </div>
    </details>
  );
}

// ProcessFields shows the live process details of a service or the collector.
function ProcessFields({ state }: { state: ProcessState }) {
  const running = state.status === "running";
  return (
    <>
      {state.pid && (
        <Field label={running ? "PID" : "PID (exited)"} mono>
          {state.pid}
        </Field>
      )}
      {state.pgid && (
        <Field label="Process group (PGID)" mono>
          <span title={running ? `kill -- -${state.pgid} signals the process and everything it spawned` : undefined}>
            {state.pgid}
          </span>
        </Field>
      )}
      {state.startedAt && <Field label="Started at">{formatDateTime(state.startedAt)}</Field>}
      {state.stoppedAt && <Field label="Stopped at">{formatDateTime(state.stoppedAt)}</Field>}
      {state.error && (
        <Field label={state.status === "failed" ? "Could not start" : "Exit reason"} full mono>
          {state.error}
        </Field>
      )}
    </>
  );
}

function EnvironmentSection() {
  const environment = useProjectStore((state) => state.project.environment);
  // Environment edits are kept locally; the backend does not expose an update API yet.
  const [projectEnv, setProjectEnv] = useState<Map<string, string>>(environment);
  useEffect(() => {
    setProjectEnv(environment);
  }, [environment]);

  return (
    <section className="panel settings-section">
      <div className="panel-head">
        <div>
          <h2>Shared environment</h2>
          <p>Variables applied to every service at the project scope.</p>
        </div>
      </div>
      <EnvVariablesEditor variables={projectEnv} onChange={setProjectEnv} title="Project variables" />
    </section>
  );
}

function CollectorSection({ collector }: { collector: CollectorConfig | undefined }) {
  const collectorState = useProjectStore((state) => state.status.collector);
  if (!collector) {
    return (
      <section className="panel settings-section">
        <div className="panel-head">
          <div>
            <h2>Collector</h2>
            <p>Configuration details for the OpenTelemetry collector.</p>
          </div>
        </div>
        <div className="panel-empty">No collector configuration available.</div>
      </section>
    );
  }

  return (
    <section className="panel settings-section">
      <div className="panel-head">
        <div>
          <h2>Collector</h2>
          <p>Configuration details for the OpenTelemetry collector.</p>
        </div>
        <ProcessStatusPill state={collectorState} />
      </div>
      <div className="form-grid">
        <Field label="Binary location" full mono>
          {collector.location || "—"}
        </Field>
        <Field label="Arguments" full mono>
          {collector.arguments.length > 0 ? collector.arguments.join(" ") : "—"}
        </Field>
        <ProcessFields state={collectorState} />
        {collector.logFile && (
          <Field label="Configuration file" full mono>
            {collector.logFile}
          </Field>
        )}
      </div>
      <EnvVariablesEditor variables={collector.env} readOnly title="Collector environment" />
    </section>
  );
}
