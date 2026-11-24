import {
  Project,
  Binary,
  CollectorConfig,
  Log,
  ProcessState,
  ProjectStatus,
  type MetricInfo,
  type MetricPoint,
  type MetricSeriesData,
  type MetricType,
  type Interruption,
  type ProcessStatus,
  type SpanKind,
  type SpanStatus,
  type TraceSpan,
  type TraceSummary,
} from "../models/models";
import { parseBackendTimestamp } from "@/lib/format";

type RawObject = Record<string, unknown>;

export class APIError {
  message: string;
  // HTTP status of a failed request; undefined if the request didn't get a response.
  status?: number;

  constructor(message: string, status?: number) {
    this.message = message;
    this.status = status;
  }
}

// GetVersion returns ldev's version, like "0.1.0".
export async function GetVersion(): Promise<string | APIError> {
  const raw = await call("/api/health");
  return raw instanceof APIError ? raw : asString(raw.version);
}

export async function GetCollector(): Promise<CollectorConfig | APIError> {
  const raw = await call("/api/project/collector");
  if (raw instanceof APIError) return raw;

  return new CollectorConfig({
    location: asString(raw.location),
    arguments: Array.isArray(raw.arguments) ? raw.arguments.map(String) : [],
    logFile: asString(raw.log_file ?? raw.logFile),
    env: toStringMap(raw.env),
    status: toProcessStatus(raw.status),
  });
}

export async function GetProject(): Promise<Project | APIError> {
  const raw = await call("/api/project/info");
  return raw instanceof APIError ? raw : toProject(raw);
}

// SetSharedEnvironment replaces the shared variables held by ldev. Services get them when they
// restart; SaveProject writes them to the Projectfile.
export function SetSharedEnvironment(environment: Map<string, string>): Promise<Project | APIError> {
  return changeProject("PUT", "/api/project/env", { environment: Object.fromEntries(environment) });
}

// SetServiceEnvironment replaces a service's own variables; see SetSharedEnvironment.
export function SetServiceEnvironment(name: string, environment: Map<string, string>): Promise<Project | APIError> {
  return changeProject("PUT", `/api/project/services/${encodeURIComponent(name)}/env`, {
    environment: Object.fromEntries(environment),
  });
}

// SaveProject writes the edited variables to the Projectfile. It returns an APIError with status
// 409, and writes nothing, if the file was changed by something else since ldev read it.
export function SaveProject(): Promise<Project | APIError> {
  return changeProject("POST", "/api/project/save");
}

// DiscardEnvironmentChanges drops the edits and reads the variables from the Projectfile again.
export function DiscardEnvironmentChanges(): Promise<Project | APIError> {
  return changeProject("POST", "/api/project/env/discard");
}

// RestartService stops a service, if it is running, and starts it with the edited variables.
export function RestartService(name: string): Promise<Project | APIError> {
  return changeProject("POST", `/api/project/services/${encodeURIComponent(name)}/restart`);
}

export type OutputStream = "stdout" | "stderr";

// ServiceOutput is the end of what a service wrote to stdout or stderr.
export interface ServiceOutput {
  stream: OutputStream;
  // Path of the file holding the whole output; empty if the service failed before it existed.
  path: string;
  // The last lines, oldest first. ldev cuts overly long lines.
  lines: string[];
  // Set when the file has more output before these lines.
  truncated: boolean;
}

// GetServiceOutput returns the last `tail` lines (at most 5000) a service wrote to stream. The
// output of earlier runs is kept, so it continues across restarts.
export async function GetServiceOutput(
  name: string,
  stream: OutputStream,
  tail: number,
): Promise<ServiceOutput | APIError> {
  const params = new URLSearchParams({ stream, tail: String(tail) });
  const raw = await call(`/api/project/services/${encodeURIComponent(name)}/output?${params}`);
  if (raw instanceof APIError) return raw;
  return {
    stream,
    path: asString(raw.path),
    lines: Array.isArray(raw.lines) ? raw.lines.map(String) : [],
    truncated: raw.truncated === true,
  };
}

async function changeProject(method: string, path: string, body?: unknown): Promise<Project | APIError> {
  const init: RequestInit = { method };
  if (body !== undefined) {
    init.headers = { "Content-Type": "application/json" };
    init.body = JSON.stringify(body);
  }
  const raw = await call(path, init);
  return raw instanceof APIError ? raw : toProject(raw);
}

function toProject(raw: RawObject): Project {
  const binaries = new Map<string, Binary>();
  if (isObject(raw.binaries)) {
    for (const [name, value] of Object.entries(raw.binaries)) {
      const spec: RawObject = isObject(value) ? value : {};
      binaries.set(
        name,
        new Binary({
          name,
          commandLine: asString(spec.command ?? spec.commandLine),
          environment: toStringMap(spec.environment),
          environmentUnsaved: spec.environmentUnsaved === true,
          restartPending: spec.restartPending === true,
        }),
      );
    }
  }

  return new Project({
    startedAt: toDate(raw.startAt ?? raw.startedAt),
    projectfile: asString(raw.projectfile),
    binaries,
    environment: toStringMap(raw.environment),
    environmentUnsaved: raw.environmentUnsaved === true,
    unsavedChanges: raw.unsavedChanges === true,
  });
}

// GetProjectStatus returns the live status of every service and the collector. It is cheap, so
// the UI polls it.
export async function GetProjectStatus(): Promise<ProjectStatus | APIError> {
  const raw = await call("/api/project/status");
  if (raw instanceof APIError) return raw;

  const services = new Map<string, ProcessState>();
  if (isObject(raw.services)) {
    for (const [name, value] of Object.entries(raw.services)) {
      services.set(name, toProcessState(value));
    }
  }
  return new ProjectStatus({ services, collector: toProcessState(raw.collector) });
}

function toProcessState(value: unknown): ProcessState {
  const raw: RawObject = isObject(value) ? value : {};
  const error = asString(raw.error);
  return new ProcessState({
    status: toProcessStatus(raw.status),
    pid: asPositiveInt(raw.pid),
    pgid: asPositiveInt(raw.pgid),
    startedAt: toDate(raw.startedAt),
    stoppedAt: toDate(raw.stoppedAt),
    error: error || undefined,
  });
}

export class ListLogsOpts {
  from?: Date | null;
  until?: Date | null;

  empty() {
    return this.from == null && this.until == null;
  }
}

export class ListLogsResponse {
  logs!: Log[];
}

export async function ListLogs(opts: ListLogsOpts): Promise<ListLogsResponse | APIError> {
  let query = "";
  if (!opts.empty()) {
    const params = new URLSearchParams();
    if (opts.from) {
      params.set("from", opts.from.getTime().toString());
    }
    if (opts.until) {
      params.set("to", opts.until.getTime().toString());
    }
    query = "?" + params.toString();
  }

  const raw = await call(`/api/project/logs${query}`);
  if (raw instanceof APIError) return raw;

  const response = new ListLogsResponse();
  response.logs = (Array.isArray(raw.logs) ? raw.logs : []).filter(isObject).map(
    (log) =>
      new Log({
        id: asString(log.id),
        timestamp: asString(log.timestamp),
        time: parseBackendTimestamp(log.timestamp),
        level: asString(log.level).toLowerCase(),
        service: asString(log.service),
        message: asString(log.message),
        traceId: asTelemetryId(log.trace_id ?? log.traceId),
        spanId: asTelemetryId(log.span_id ?? log.spanId),
        attributes: isObject(log.attributes) ? toStringMap(log.attributes) : undefined,
      }),
  );
  return response;
}

// TimeRange limits a query to [from, to]; both are optional.
export interface TimeRange {
  from?: Date;
  to?: Date;
}

function timeRangeParams(range: TimeRange): URLSearchParams {
  const params = new URLSearchParams();
  if (range.from) params.set("from", range.from.getTime().toString());
  if (range.to) params.set("to", range.to.getTime().toString());
  return params;
}

// ListMetrics returns the metrics with points in the range, sorted by service and name.
export async function ListMetrics(range: TimeRange): Promise<MetricInfo[] | APIError> {
  const raw = await call(`/api/project/metrics?${timeRangeParams(range)}`);
  if (raw instanceof APIError) return raw;
  return (Array.isArray(raw.metrics) ? raw.metrics : []).filter(isObject).map(toMetricInfo);
}

// GetMetricSeries returns the series of one metric with their points in the range. It returns an
// APIError with status 404 when the service hasn't reported the metric (or it has expired).
export async function GetMetricSeries(
  service: string,
  name: string,
  range: TimeRange,
): Promise<MetricSeriesData | APIError> {
  const params = timeRangeParams(range);
  params.set("service", service);
  params.set("name", name);
  const raw = await call(`/api/project/metrics/series?${params}`);
  if (raw instanceof APIError) return raw;

  return {
    metric: toMetricInfo(isObject(raw.metric) ? raw.metric : {}),
    series: (Array.isArray(raw.series) ? raw.series : []).filter(isObject).map((series) => ({
      attributes: Object.fromEntries(toStringMap(series.attributes)),
      points: (Array.isArray(series.points) ? series.points : []).filter(isObject).map(toMetricPoint),
    })),
  };
}

export interface ListTracesOpts extends TimeRange {
  services?: string[];
  status?: "ok" | "error";
  minDurationMs?: number;
  // Matches the start of a trace ID, or part of the root operation or a service name.
  query?: string;
  limit?: number;
}

export interface TraceList {
  traces: TraceSummary[];
  // How many traces matched; traces holds at most the limit of them (the newest).
  total: number;
}

export async function ListTraces(opts: ListTracesOpts): Promise<TraceList | APIError> {
  const params = timeRangeParams(opts);
  if (opts.services) params.set("services", opts.services.join(","));
  if (opts.status) params.set("status", opts.status);
  if (opts.minDurationMs) params.set("minDuration", String(opts.minDurationMs));
  if (opts.query?.trim()) params.set("q", opts.query.trim());
  if (opts.limit) params.set("limit", String(opts.limit));
  const raw = await call(`/api/project/traces?${params}`);
  if (raw instanceof APIError) return raw;

  return {
    total: asNumber(raw.total) ?? 0,
    traces: (Array.isArray(raw.traces) ? raw.traces : []).filter(isObject).map((t) => ({
      traceId: asString(t.traceId),
      rootName: asString(t.rootName),
      rootService: asString(t.rootService),
      rootMissing: t.rootMissing === true,
      start: toPreciseTime(t.start),
      durationMs: asNumber(t.durationMs) ?? 0,
      spanCount: asNumber(t.spanCount) ?? 0,
      errorCount: asNumber(t.errorCount) ?? 0,
      services: Array.isArray(t.services) ? t.services.map(String) : [],
      interruptions: toInterruptions(t.interruptions),
    })),
  };
}

function toInterruptions(value: unknown): Interruption[] {
  return (Array.isArray(value) ? value : []).filter(isObject).map((i) => ({
    service: asString(i.service),
    at: toPreciseTime(i.at),
    crashed: i.crashed === true,
    reason: asString(i.reason),
  }));
}

export interface Trace {
  // Sorted by start time.
  spans: TraceSpan[];
  interruptions: Interruption[];
}

// GetTrace returns the spans of a trace, or an APIError with status 404 when the trace is unknown
// (never received, or dropped to make room for newer ones).
export async function GetTrace(traceId: string): Promise<Trace | APIError> {
  const raw = await call(`/api/project/traces/${encodeURIComponent(traceId)}`);
  if (raw instanceof APIError) return raw;
  const spans = (Array.isArray(raw.spans) ? raw.spans : []).filter(isObject).map((s) => ({
    traceId: asString(s.traceId),
    spanId: asString(s.spanId),
    parentSpanId: asString(s.parentSpanId),
    name: asString(s.name),
    kind: (SPAN_KINDS.has(asString(s.kind)) ? asString(s.kind) : "unspecified") as SpanKind,
    service: asString(s.service),
    scope: asString(s.scope),
    start: toPreciseTime(s.start),
    durationMs: asNumber(s.durationMs) ?? 0,
    status: (["ok", "error"].includes(asString(s.status)) ? asString(s.status) : "unset") as SpanStatus,
    statusMessage: asString(s.statusMessage),
    attributes: isObject(s.attributes) ? s.attributes : {},
    resource: isObject(s.resource) ? s.resource : {},
    events: (Array.isArray(s.events) ? s.events : []).filter(isObject).map((e) => ({
      time: toPreciseTime(e.time),
      name: asString(e.name),
      attributes: isObject(e.attributes) ? e.attributes : {},
    })),
  }));
  return { spans, interruptions: toInterruptions(raw.interruptions) };
}

const SPAN_KINDS: ReadonlySet<string> = new Set<SpanKind>([
  "internal",
  "server",
  "client",
  "producer",
  "consumer",
  "unspecified",
]);

// toPreciseTime parses an RFC 3339 timestamp to epoch milliseconds, keeping the sub-millisecond
// digits that Date drops: spans are often shorter than a millisecond.
function toPreciseTime(value: unknown): number {
  const text = asString(value);
  const ms = Date.parse(text);
  if (Number.isNaN(ms)) return NaN;
  const fraction = /\.(\d+)/.exec(text)?.[1] ?? "";
  return ms - (ms % 1000) + Number(`0.${fraction || "0"}`) * 1000;
}

const METRIC_TYPES: ReadonlySet<string> = new Set<MetricType>([
  "gauge",
  "counter",
  "updowncounter",
  "histogram",
  "exponential_histogram",
  "summary",
]);

function toMetricInfo(raw: RawObject): MetricInfo {
  const type = asString(raw.type);
  return {
    service: asString(raw.service),
    name: asString(raw.name),
    description: asString(raw.description),
    unit: asString(raw.unit),
    type: (METRIC_TYPES.has(type) ? type : "gauge") as MetricType,
    temporality: asString(raw.temporality),
    attributeKeys: Array.isArray(raw.attributeKeys) ? raw.attributeKeys.map(String) : [],
    seriesCount: asNumber(raw.seriesCount) ?? 0,
    firstPoint: toDate(raw.firstPoint)?.getTime() ?? NaN,
    lastPoint: toDate(raw.lastPoint)?.getTime() ?? NaN,
  };
}

function toMetricPoint(raw: RawObject): MetricPoint {
  return {
    time: toDate(raw.time)?.getTime() ?? NaN,
    value: asNumber(raw.value),
    increase: asNumber(raw.increase),
    rate: asNumber(raw.rate),
    count: asNumber(raw.count),
    sum: asNumber(raw.sum),
    avg: asNumber(raw.avg),
    min: asNumber(raw.min),
    max: asNumber(raw.max),
    p50: asNumber(raw.p50),
    p95: asNumber(raw.p95),
    p99: asNumber(raw.p99),
  };
}

function asNumber(value: unknown): number | undefined {
  return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

// Trace/span IDs arrive hex-encoded; an empty or all-zero ID means "no span".
function asTelemetryId(value: unknown): string | undefined {
  const id = asString(value).trim().toLowerCase();
  return /^[0-9a-f]+$/.test(id) && /[1-9a-f]/.test(id) ? id : undefined;
}

async function call(path: string, init: RequestInit = { method: "GET" }): Promise<RawObject | APIError> {
  const response = await fetch(path, init);

  let body: unknown = null;
  try {
    body = await response.json();
  } catch {
    body = null;
  }

  if (!response.ok) {
    const message =
      isObject(body) && typeof body.message === "string" && body.message
        ? body.message
        : `Request failed with status ${response.status}`;
    return new APIError(message, response.status);
  }

  if (!isObject(body)) {
    return new APIError("Unexpected response from the Localdev backend");
  }
  return body;
}

function isObject(value: unknown): value is RawObject {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function asPositiveInt(value: unknown): number | undefined {
  return typeof value === "number" && Number.isInteger(value) && value > 0 ? value : undefined;
}

function asString(value: unknown): string {
  return value == null ? "" : String(value);
}

function toStringMap(value: unknown): Map<string, string> {
  const result = new Map<string, string>();
  if (value instanceof Map) {
    for (const [k, v] of value.entries()) result.set(String(k), String(v));
  } else if (isObject(value)) {
    for (const [k, v] of Object.entries(value)) result.set(k, String(v));
  }
  return result;
}

function toDate(value: unknown): Date | undefined {
  if (typeof value !== "string" && typeof value !== "number") return undefined;
  const date = new Date(value);
  // Go's zero time ("0001-01-01T00:00:00Z") means "not set".
  if (Number.isNaN(date.getTime()) || date.getFullYear() <= 1) return undefined;
  return date;
}

function toProcessStatus(value: unknown): ProcessStatus {
  const status = asString(value).toLowerCase();
  switch (status) {
    case "running":
    case "stopped":
    case "crashed":
    case "failed":
    case "invalid":
      return status;
    default:
      return "unknown";
  }
}
