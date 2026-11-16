import { create } from "zustand";
import { devtools, persist } from "zustand/middleware";

import { GetProject, GetCollector, APIError } from "@/api/api";
import { Project, Binary } from "@/models/models";

export interface ProjectState {
  project: Project;
  loading: boolean;
  // True once the project information has been loaded successfully at least once.
  loaded: boolean;
  // Message of the last failed load, or null when the backend is reachable.
  error: string | null;
  load: () => Promise<void>;
  getBinaries: () => Map<string, Binary>;
}

export const useProjectStore = create<ProjectState>()(
  devtools(
    persist(
      (set, get) => ({
        project: new Project({}),
        loading: true,
        loaded: false,
        error: null,

        load: async () => {
          set(() => ({ loading: true }));
          try {
            // Load project and collector data in parallel
            const [projectData, collectorData] = await Promise.all([
              GetProject(),
              GetCollector().catch((error: unknown) => new APIError(String(error))),
            ]);

            if (projectData instanceof APIError) {
              throw new Error(projectData.message || "Failed to load project information");
            }

            // Attach collector config to project when it loaded successfully.
            if (!(collectorData instanceof APIError)) {
              projectData.collectorConfig = collectorData;
            }
            set(() => ({ project: projectData, loaded: true, error: null }));
          } catch (error) {
            set(() => ({
              error: error instanceof Error ? error.message : "The Localdev backend is unreachable.",
            }));
            throw error;
          } finally {
            set(() => ({ loading: false }));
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
