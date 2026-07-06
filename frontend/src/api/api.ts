import { Project, CollectorConfig, Log } from "../models/models";

const BACKEND_DOMAIN = "http://localhost:2345";

export async function GetCollector(): Promise<CollectorConfig | APIError> {
  return await call("/api/project/collector", CollectorConfig);
}

export async function GetProject(): Promise<Project | APIError> {
  return await call("/api/project/info", Project);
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

export class APIError {
  message!: string;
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

  const url = `/api/project/logs${query}`;
  const result = await call(url, ListLogsResponse);
  return Promise.resolve(result);
}

async function call<T extends object>(path: string, obj: new(data: Partial<T>) => T, opts = { method: "GET" }): Promise<T | APIError>  {
  const response = await fetch(`${BACKEND_DOMAIN}${path}`, opts);
  
  if (!response.ok) {
    console.debug(response.body);
    return Promise.resolve((await response.json()) as APIError);
  }

  const result = (await response.json()) as T;
  const newObj = new obj({});
  return Promise.resolve(Object.assign(newObj as object, result as object) as T);
}
