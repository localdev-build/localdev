export class Binary {
  name!: string;
  commandLine!: string;
  binaryPath?: string;
  // The service's own variables being edited, without the shared ones and localdev's defaults.
  environment!: Map<string, string>;
  // The edited variables differ from the Projectfile.
  environmentUnsaved!: boolean;
  // The service would start with a different environment than its process has now.
  restartPending!: boolean;

  constructor(data: Partial<Binary>) {
    this.name = "";
    this.commandLine = "";
    this.environment = new Map<string, string>();
    this.environmentUnsaved = false;
    this.restartPending = false;
    Object.assign(this, data);
  }
}

// Status of a service or the collector, as reported by /api/project/status:
//  - running
//  - stopped: exited cleanly, or stopped by localdev
//  - crashed: exited with an error
//  - failed: could not be started
//  - invalid: not started yet
//  - unknown: no status received (yet)
export type ProcessStatus = "running" | "stopped" | "crashed" | "failed" | "invalid" | "unknown";

export class ProcessState {
  status: ProcessStatus = "unknown";
  // Kept after the process exits; undefined if it never ran. The PGID covers everything the
  // process spawned: `kill -- -<pgid>` signals the whole group.
  pid?: number;
  pgid?: number;
  startedAt?: Date;
  stoppedAt?: Date;
  // Why a crashed or failed process isn't running (exit status, signal, start error).
  error?: string;

  constructor(data: Partial<ProcessState>) {
    Object.assign(this, data);
  }
}

export class ProjectStatus {
  services: Map<string, ProcessState> = new Map();
  collector: ProcessState = new ProcessState({});

  constructor(data: Partial<ProjectStatus>) {
    Object.assign(this, data);
  }
}

export class CollectorConfig {
  location!: string;
  arguments!: string[];
  // The backend reports this as `log_file`, but the value is the path of the
  // generated collector configuration file.
  logFile!: string;
  env!: Map<string, string>;
  status!: ProcessStatus;

  constructor(data: Partial<CollectorConfig>) {
    this.location = "";
    this.arguments = [];
    this.logFile = "";
    this.env = new Map<string, string>();
    this.status = "unknown";
    Object.assign(this, data);
  }
}

export class Project {
  startedAt?: Date;
  // Path of the file "Save to Projectfile" writes to.
  projectfile!: string;
  binaries!: Map<string, Binary>;
  // The shared variables being edited.
  environment!: Map<string, string>;
  // The shared variables differ from the Projectfile.
  environmentUnsaved!: boolean;
  // The shared variables or those of any service differ from the Projectfile.
  unsavedChanges!: boolean;
  collectorConfig?: CollectorConfig;

  constructor(data: Partial<Project>) {
    this.projectfile = "";
    this.binaries = new Map<string, Binary>();
    this.environment = new Map<string, string>();
    this.environmentUnsaved = false;
    this.unsavedChanges = false;
    Object.assign(this, data);
  }
}

export enum LogLevel {
  Trace = "trace",
  Debug = "debug",
  Info = "info",
  Warn = "warn",
  Error = "error",
  Fatal = "fatal",
}

export class Log {
  id!: string;
  // Raw timestamp exactly as sent by the backend ("YYYY-MM-DD HH:MM:SS", local time).
  timestamp!: string;
  // Parsed timestamp in epoch milliseconds (NaN when the backend value is unparsable).
  time!: number;
  level!: string;
  service!: string;
  message!: string;
  // Lowercase hex IDs of the span the log was emitted in; undefined when the
  // log was not recorded inside a trace.
  traceId?: string;
  spanId?: string;

  attributes?: Map<string, string>;

  constructor(data: Partial<Log>) {
    Object.assign(this, data);
  }
}

// Kinds of metric, as reported by /api/project/metrics.
export type MetricType =
  | "gauge"
  | "counter"
  | "updowncounter"
  | "histogram"
  | "exponential_histogram"
  | "summary";

export interface MetricInfo {
  service: string;
  name: string;
  description: string;
  // UCUM unit as reported by the service ("ms", "By", "{request}", …); may be empty.
  unit: string;
  type: MetricType;
  // "delta" or "cumulative" for counters and histograms; empty otherwise.
  temporality: string;
  attributeKeys: string[];
  seriesCount: number;
  // Epoch milliseconds of the oldest and newest stored points.
  firstPoint: number;
  lastPoint: number;
}

// A point prepared for charting by the backend. Which fields are set depends on the metric type
// (see MetricType); missing fields are unknown.
export interface MetricPoint {
  // Epoch milliseconds.
  time: number;
  // Gauges and up-down counters: the value. Counters: the total.
  value?: number;
  // Counters: since the previous point.
  increase?: number;
  rate?: number;
  // Histograms (for the point's interval) and summaries.
  count?: number;
  sum?: number;
  avg?: number;
  min?: number;
  max?: number;
  p50?: number;
  p95?: number;
  p99?: number;
}

export interface MetricSeries {
  attributes: Record<string, string>;
  points: MetricPoint[];
}

export interface MetricSeriesData {
  metric: MetricInfo;
  series: MetricSeries[];
}

// One entry of the trace list (GET /api/project/traces).
export interface TraceSummary {
  traceId: string;
  // The root span's operation and service; the earliest span's when rootMissing.
  rootName: string;
  rootService: string;
  // The root span hasn't been received (yet).
  rootMissing: boolean;
  // Epoch milliseconds.
  start: number;
  durationMs: number;
  spanCount: number;
  errorCount: number;
  services: string[];
  // Service processes that stopped while the trace was incomplete, probably cutting it short.
  interruptions: Interruption[];
}

// A service process that stopped on its own (crashed, or exited) while a trace was in progress:
// spans it hadn't finished, or hadn't sent yet, were lost.
export interface Interruption {
  service: string;
  // Epoch milliseconds.
  at: number;
  // A non-zero exit status or a kill signal; false for a clean exit.
  crashed: boolean;
  reason: string;
}

export type SpanKind = "internal" | "server" | "client" | "producer" | "consumer" | "unspecified";
export type SpanStatus = "ok" | "error" | "unset";

export interface SpanEvent {
  // Epoch milliseconds.
  time: number;
  name: string;
  attributes: Record<string, unknown>;
}

export interface TraceSpan {
  traceId: string;
  spanId: string;
  // Empty for a root span.
  parentSpanId: string;
  name: string;
  kind: SpanKind;
  service: string;
  // The instrumentation library that created the span.
  scope: string;
  // Epoch milliseconds (with sub-millisecond precision).
  start: number;
  durationMs: number;
  status: SpanStatus;
  statusMessage: string;
  attributes: Record<string, unknown>;
  // Describes the process that reported the span (service.version, host.name, …).
  resource: Record<string, unknown>;
  events: SpanEvent[];
}
