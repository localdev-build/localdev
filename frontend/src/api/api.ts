import { Project, CollectorConfig, Log } from "../models/models";

const BACKEND_DOMAIN = "http://localhost:2345";

export async function GetCollector(): Promise<CollectorConfig> {
  const data = await call<any>("/api/project/collector");

  // Convert env from plain object to Map
  const envMap = data.env ? new Map(Object.entries(data.env)) : new Map();

  return new CollectorConfig({
    location: data.location,
    arguments: data.arguments,
    logFile: data.log_file,
    env: envMap,
    status: data.status,
  });
}

export async function GetProject(): Promise<Project> {
  const data = await call<any>("/api/project/info");

  // Convert plain object to Map for binaries
  const binariesMap = new Map<string, any>();
  if (data.binaries) {
    Object.entries(data.binaries).forEach(([key, value]: [string, any]) => {
      // Map backend field names to frontend model field names
      // Backend: command, environment
      // Frontend: commandLine, environmentVariables
      const binary = {
        name: key,
        commandLine: value.command,
        environmentVariables: value.environment
          ? new Map(Object.entries(value.environment))
          : undefined,
      };
      binariesMap.set(key, binary);
    });
  }

  const project = new Project({
    startedAt: data.startAt,
    binaries: binariesMap,
  });

  return project;
}

export class ListLogsOpts {
  from?: Date | null;
  until?: Date | null;

  empty() {
    if (this.from != null) {
      return false;
    }

    if (this.until != null) {
      return false;
    }
    return true;
  }
}

export class ListLogsResponse {
  logs!: Log[];
}

export async function ListLogs(opts: ListLogsOpts): Promise<ListLogsResponse> {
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

  const url = `/api/project/logs${query}`;
  const data = await call<any>(url);

  // Convert log attributes from plain objects to Maps
  if (data.logs) {
    data.logs = data.logs.map((log: any) => {
      if (log.attributes) {
        log.attributes = new Map(Object.entries(log.attributes));
      }
      return log;
    });
  }

  return data as ListLogsResponse;
}

async function call<T>(path: string, opts = { method: "GET" }): Promise<T> {
  const response = await fetch(`${BACKEND_DOMAIN}${path}`, opts);
  // console.debug(response.status);
  if (!response.ok) {
    console.debug(response.body);
    throw new Error("could not call the API endpoint: " + response.statusText);
  }

  return (await response.json()) as T;
}
