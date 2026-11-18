import { create } from "zustand";
import { devtools, persist } from "zustand/middleware";

import {
  APIError,
  DiscardEnvironmentChanges,
  GetCollector,
  GetProject,
  GetProjectStatus,
  RestartService,
  SaveProject,
  SetServiceEnvironment,
  SetSharedEnvironment,
} from "@/api/api";
import { Project, Binary, ProjectStatus, ProcessState } from "@/models/models";

export interface ProjectState {
  project: Project;
  loading: boolean;
  // True once the project information has been loaded successfully at least once.
  loaded: boolean;
  // Message of the last failed load, or null when the backend is reachable.
  error: string | null;
  // Live status of the services and the collector; refreshed by refreshStatus. Kept apart from
  // `project` so polling it doesn't re-create the project (and reset edits in progress).
  status: ProjectStatus;
  // Services being restarted right now.
  restarting: ReadonlySet<string>;
  load: () => Promise<void>;
  // Fetches the status only. Failures mark the backend as unreachable; the next success
  // clears that (and loads the project if it never loaded).
  refreshStatus: () => Promise<void>;
  getBinaries: () => Map<string, Binary>;
  // The actions below resolve to what went wrong, or to null when they succeeded.
  setSharedEnvironment: (environment: Map<string, string>) => Promise<APIError | null>;
  setServiceEnvironment: (name: string, environment: Map<string, string>) => Promise<APIError | null>;
  saveEnvironment: () => Promise<APIError | null>;
  discardEnvironmentChanges: () => Promise<APIError | null>;
  restartServices: (names: string[]) => Promise<APIError | null>;
}

// Each edit sends a service's whole set of variables, so edits must reach ldev in the order they
// were made: a slow request must not overwrite a newer one.
let lastProjectChange: Promise<unknown> = Promise.resolve();

function inOrder<T>(change: () => Promise<T>): Promise<T> {
  const result = lastProjectChange.then(change, change);
  lastProjectChange = result.catch(() => {});
  return result;
}

const UNKNOWN_STATUS = new ProjectStatus({});
// One shared instance, so selectors falling back to it return a stable reference.
const UNKNOWN_PROCESS = new ProcessState({});

export const useProjectStore = create<ProjectState>()(
  devtools(
    persist(
      (set, get) => {
        // applyChange runs a request that answers with the updated project, and shows the answer.
        const applyChange = (request: () => Promise<Project | APIError>) =>
          inOrder(async () => {
            const result = await request().catch((error: unknown) => new APIError(String(error)));
            if (result instanceof APIError) return result;
            result.collectorConfig = get().project.collectorConfig;
            set(() => ({ project: result }));
            return null;
          });

        return {
          project: new Project({}),
          status: UNKNOWN_STATUS,
          restarting: new Set<string>(),
          loading: true,
          loaded: false,
          error: null,

          load: async () => {
            set(() => ({ loading: true }));
            try {
              // Load project, collector and status data in parallel
              const [projectData, collectorData, statusData] = await Promise.all([
                GetProject(),
                GetCollector().catch((error: unknown) => new APIError(String(error))),
                GetProjectStatus().catch((error: unknown) => new APIError(String(error))),
              ]);

              if (projectData instanceof APIError) {
                throw new Error(projectData.message || "Failed to load project information");
              }

              // Attach collector config to project when it loaded successfully.
              if (!(collectorData instanceof APIError)) {
                projectData.collectorConfig = collectorData;
              }
              set(() => ({
                project: projectData,
                loaded: true,
                error: null,
                ...(statusData instanceof APIError ? {} : { status: statusData }),
              }));
            } catch (error) {
              set(() => ({
                error: error instanceof Error ? error.message : "The Localdev backend is unreachable.",
              }));
              throw error;
            } finally {
              set(() => ({ loading: false }));
            }
          },
          refreshStatus: async () => {
            let statusData: ProjectStatus | APIError;
            try {
              statusData = await GetProjectStatus();
            } catch (error) {
              statusData = new APIError(String(error));
            }
            if (statusData instanceof APIError) {
              set(() => ({ error: statusData.message || "The Localdev backend is unreachable." }));
              return;
            }
            set(() => ({ status: statusData, error: null }));
            if (!get().loaded && !get().loading) {
              await get().load().catch(() => {});
            }
          },
          getBinaries: () => {
            return get().project.binaries;
          },
          setSharedEnvironment: (environment) => applyChange(() => SetSharedEnvironment(environment)),
          setServiceEnvironment: (name, environment) => applyChange(() => SetServiceEnvironment(name, environment)),
          saveEnvironment: () => applyChange(SaveProject),
          discardEnvironmentChanges: () => applyChange(DiscardEnvironmentChanges),
          restartServices: async (names) => {
            set((state) => ({ restarting: new Set([...state.restarting, ...names]) }));
            // Not in order with the edits: stopping a service can take seconds.
            const results = await Promise.all(
              names.map((name) => RestartService(name).catch((error: unknown) => new APIError(String(error)))),
            );
            const reloadFailure = await applyChange(GetProject);
            set((state) => ({ restarting: new Set([...state.restarting].filter((name) => !names.includes(name))) }));
            await get().refreshStatus();
            return results.find((result) => result instanceof APIError) ?? reloadFailure;
          },
        };
      },
      {
        name: "project-store",
        // Don't persist the project - it's loaded fresh on startup
        // Maps don't serialize properly to JSON
        partialize: () => ({}),
      },
    ),
  ),
);

// useServiceState returns the live state of a service; "unknown" until the status has loaded.
export function useServiceState(name: string): ProcessState {
  return useProjectStore((state) => state.status.services.get(name) ?? UNKNOWN_PROCESS);
}
