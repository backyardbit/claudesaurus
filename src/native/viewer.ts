import type { createPrHandler } from "../main/prIpc";
import type { ProjectEvent, ProjectsApi, ProjectsStart } from "../shared/projects";
import { openChatPage } from "./host";

export type Viewer = {
  request(
    operation: string,
    ...args: unknown[]
  ): Promise<
    | undefined
    | ProjectsStart
    | Awaited<ReturnType<ProjectsApi[keyof ProjectsApi]>>
    | Awaited<ReturnType<ReturnType<typeof createPrHandler>>>
  >;
  focus?(focused: boolean): void;
  close?(): void;
};

export function openViewer(
  name: "pr" | "projects",
  create: (tools: {
    copy(text: string): void;
    quit(): void;
    event(event: ProjectEvent | boolean): void;
  }) => Viewer,
) {
  let viewer: Viewer;
  const page = openChatPage({
    cwd: process.cwd(),
    history: () => [],
    onDraft: () => false,
    onNavigate: () => {},
    onQuit: () => {
      viewer.close?.();
      page.root.stop();
    },
    onFocus: (focused) => viewer.focus?.(focused),
    viewer: {
      name,
      create: (event) => {
        viewer = create({
          copy: (text) => page.root.setClipboard(text),
          quit: () => {
            viewer.close?.();
            page.root.stop();
          },
          event,
        });
        return viewer;
      },
    },
  });
  page.onMessage((message) => {
    if (message.type === "quit") {
      viewer.close?.();
      page.root.stop();
    }
    if (message.type === "copy") page.root.setClipboard(message.text);
  });
}
