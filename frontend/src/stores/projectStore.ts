import { create } from "zustand";
import { devtools, persist } from "zustand/middleware";

import { GetProject, GetCollector, GetProjectStatus, APIError } from "@/api/api";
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
  load: () => Promise<void>;
  // Fetches the status only. Failures mark the backend as unreachable; the next success
  // clears that (and loads the project if it never loaded).
  refreshStatus: () => Promise<void>;
  getBinaries: () => Map<string, Binary>;
}

const UNKNOWN_STATUS = new ProjectStatus({});
// One shared instance, so selectors falling back to it return a stable reference.
const UNKNOWN_PROCESS = new ProcessState({});

export const useProjectStore = create<ProjectState>()(
  devtools(
    persist(
      (set, get) => ({
        project: new Project({}),
        status: UNKNOWN_STATUS,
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
      }),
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
