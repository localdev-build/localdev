import { create } from "zustand";
import { devtools, persist } from "zustand/middleware";

import { GetProject, GetCollector } from "@/api/api";
import { Project, Binary, CollectorConfig } from "@/models/models";

export interface ProjectState {
  project: Project;
  loading: boolean;
  load: () => Promise<void>;
  getBinaries: () => Map<string, Binary>;
}

export const useProjectStore = create<ProjectState>()(
  devtools(
    persist(
      (set, get) => ({
        project: new Project({}),
        loading: true,

        load: async () => {
          set(() => ({ loading: true }));
          try {
            // Load project and collector data in parallel
            const [projectData, collectorData] = await Promise.all([
              GetProject(),
              GetCollector(),
            ]);

            if (!(projectData instanceof Project)) {
              throw new Error(projectData.message || "Failed to load project information");
            }

            // Attach collector config to project when it loaded successfully.
            if (collectorData instanceof CollectorConfig) {
              projectData.collectorConfig = collectorData;
            }
            set(() => ({ project: projectData }));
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
