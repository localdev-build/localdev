import { create } from "zustand";
import { devtools, persist } from "zustand/middleware";

import { GetProject, GetCollector } from "@/api/api";
import { Project, Binary, CollectorConfig } from "@/models/models";

export interface ProjectState {
  project: Project;
  load: () => void;
  getBinaries: () => Map<string, Binary>;
}

export const useProjectStore = create<ProjectState>()(
  devtools(
    persist(
      (set, get) => ({
        project: new Project({}),

        load: async () => {
          console.log("hello");
          // Load project and collector data in parallel
          const [projectData, collectorData] = await Promise.all([
            GetProject(),
            GetCollector(),
          ]);

          console.warn(projectData);
          console.warn(typeof projectData);
          console.warn(collectorData);
          console.warn(typeof collectorData);

          // Attach collector config to project
          if (collectorData instanceof CollectorConfig && projectData instanceof Project) {
            projectData.collectorConfig = collectorData;
          } 
          if (projectData instanceof Project) {
            set(() => ({ project: projectData }));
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
