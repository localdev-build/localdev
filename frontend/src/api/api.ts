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
  type ProcessStatus,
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
  if (raw instanceof APIError) return raw;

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
        }),
      );
    }
  }

  return new Project({
    startedAt: toDate(raw.startAt ?? raw.startedAt),
    binaries,
    environment: toStringMap(raw.environment),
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
