export const PROJECTS_CHANNEL = "claudesaurus:projects";

export type ProjectThreadStatus =
  | "needs_input"
  | "failed"
  | "working"
  | "idle"
  | "resolved"
  | "archived";

export type ProjectSummary = {
  id: string;
  name: string;
  topic: string | null;
  coordinatorSessionId: string | null;
  lastActivityAt: string | null;
  hasUnread: boolean;
  closed: boolean;
};

export type ProjectSession = {
  id: string;
  title: string;
  state: string | null;
  currentStep: string | null;
  stepsCompleted: number | null;
  stepsTotal: number | null;
};

export type ProjectFile = {
  id: string;
  filename: string;
  path: string | null;
  sizeBytes: number | null;
};

export type ProjectNotice = {
  kind: string | null;
  text: string;
  detail: string | null;
  threadId: string | null;
};

export type ProjectMessage = {
  id: string;
  threadId: string;
  author: "you" | "claude";
  sessionId: string | null;
  body: string;
  notice: ProjectNotice | null;
  createdAt: string;
  replyCount: number;
  threadStatus: ProjectThreadStatus | null;
  hasUnread: boolean;
  sessions: ProjectSession[];
  files: ProjectFile[];
  mentionedThreadIds: string[];
};

export type ProjectTimeline = { messages: ProjectMessage[]; nextCursor: string | null };
export type ProjectThreadSection = {
  status: ProjectThreadStatus;
  count: number;
  threads: ProjectMessage[];
};

export type ProjectsApi = {
  list(input: Record<string, never>): Promise<ProjectSummary[]>;
  timeline(input: { projectId: string; cursor: string | null }): Promise<ProjectTimeline>;
  threads(input: { projectId: string }): Promise<ProjectThreadSection[]>;
  thread(input: { projectId: string; threadId: string }): Promise<ProjectMessage[]>;
};

export const PROJECTS_METHODS = [
  "list",
  "timeline",
  "threads",
  "thread",
] as const satisfies readonly (keyof ProjectsApi)[];
export type ProjectsMethod = (typeof PROJECTS_METHODS)[number];

export type ProjectsBridge = {
  call<M extends ProjectsMethod>(
    method: M,
    input: Parameters<ProjectsApi[M]>[0],
  ): Promise<Awaited<ReturnType<ProjectsApi[M]>>>;
  copy(text: string): void;
  quit(): void;
};
