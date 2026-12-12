import { createContext, useContext } from "react";
import type { ProjectFile, ProjectMessage, ProjectSummary } from "../shared/projects";
import type { ProjectData } from "./data";

export type ProjectView = {
  project: ProjectSummary;
  data: ProjectData;
  threadsById: Map<string, ProjectMessage>;
  now: number;
  focused: boolean;
  openThread: (threadId: string) => void;
  openOutput: (file: ProjectFile) => void;
};

export const ProjectViewContext = createContext<ProjectView | null>(null);

export function useProjectView(): ProjectView {
  const view = useContext(ProjectViewContext);
  if (!view) throw new Error("No project is open here.");
  return view;
}
