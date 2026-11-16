export class Binary {
  name!: string;
  commandLine!: string;
  startTime?: Date;
  binaryPath?: string;
  environment!: Map<string, string>;

  constructor(data: Partial<Binary>) {
    this.name = "";
    this.commandLine = "";
    this.environment = new Map<string, string>();
    Object.assign(this, data);
  }
}

export type CollectorStatus = "running" | "stopped" | "crashed" | "invalid" | "unknown";

export class CollectorConfig {
  location!: string;
  arguments!: string[];
  // The backend reports this as `log_file`, but the value is the path of the
  // generated collector configuration file.
  logFile!: string;
  env!: Map<string, string>;
  status!: CollectorStatus;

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
