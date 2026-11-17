export class Binary {
  name!: string;
  commandLine!: string;
  binaryPath?: string;
  environment!: Map<string, string>;

  constructor(data: Partial<Binary>) {
    this.name = "";
    this.commandLine = "";
    this.environment = new Map<string, string>();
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
  binaries!: Map<string, Binary>;
  environment!: Map<string, string>;
  collectorConfig?: CollectorConfig;

  constructor(data: Partial<Project>) {
    this.binaries = new Map<string, Binary>();
    this.environment = new Map<string, string>();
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
