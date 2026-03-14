import { create } from "zustand";
import { devtools, persist } from "zustand/middleware";

import { GetProject, GetCollector } from "@/api/api";
import { Project, Binary } from "@/models/models";

export interface ProjectState {
  project: Project;
  load: () => void;
  getBinaries: () => Map<string, Binary>;
}

export const useProjectStore = create<ProjectState>()(
  devtools(
    persist(
      (set, get) => ({
        project: new Project({
          binaries: new Map<string, Binary>(),
        }),
        load: async () => {
          // Load project and collector data in parallel
          const [projectData, collectorData] = await Promise.all([
            GetProject(),
            GetCollector(),
          ]);

          // Attach collector config to project
          projectData.collectorConfig = collectorData;
          set(() => ({ project: projectData }));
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
