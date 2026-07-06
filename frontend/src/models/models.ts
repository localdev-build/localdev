export class Binary {
  name!: string;
  commandLine!: string;
  startTime!: Date;
  binaryPath!: string;
  environment!: Map<string, string>;

  constructor(data: Partial<Binary>) {    
    this.environment = new Map<string, string>();
    Object.assign(this, data);
  }
}

export class CollectorConfig {
  location!: string;
  arguments!: string[];
  logFile!: string;
  env!: Map<string, string>;
  status!: "running" | "stopped" | "crashed";

  constructor(data: Partial<CollectorConfig>) {
    Object.assign(this, data);
  }
}

export class Project {
  startedAt!: Date;
  binaries!: Map<string, Binary>;
  environment?: Map<string, string>;
  collectorConfig?: CollectorConfig;
  constructor(data: Partial<Project>) {
    this.startedAt = new Date();
    this.binaries = new Map<string, Binary>();
    this.collectorConfig = new CollectorConfig({});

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
  timestamp!: Date;
  level!: LogLevel;
  service!: string;
  message!: string;

  attributes?: Map<string, string>;

  constructor(data: Partial<Log>) {
    Object.assign(this, data);
  }
}
