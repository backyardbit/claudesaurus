export const PROJECTS_CHANNEL = "claudesaurus:projects";
export const PROJECTS_EVENT_CHANNEL = "claudesaurus:projects:event";
export const PROJECTS_FOCUS_CHANNEL = "claudesaurus:projects:focus";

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
  icon: string | null;
  color: string | null;
  coordinatorSessionId: string | null;
  viewerAccountId: string | null;
  lastActivityAt: string | null;
  hasUnread: boolean;
  waitingCount: number;
  closed: boolean;
};

export type ProjectSession = {
  id: string;
  title: string | null;
  bucket: string | null;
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

export type ProjectAttachment = { id: string; filename: string; mimeType: string | null };
export type ProjectReaction = { emoji: string; count: number; mine: boolean };
export type ProjectStep = { state: "done" | "active" | "pending"; text: string };

export type ProjectDecision = {
  question: string;
  options: { label: string; consequence: string | null }[];
  recommended: number | null;
  reason: string | null;
};

export type ProjectCardButton = {
  id: string;
  label: string;
  style: "primary" | "danger" | "default";
};
export type ProjectCardCell = { label: string | null; value: string; tone: string | null };
export type ProjectCardBlock =
  | { type: "header"; text: string }
  | { type: "section"; text: string; label: string | null }
  | { type: "context"; text: string }
  | { type: "fields"; fields: ProjectCardCell[] }
  | { type: "table"; headers: string[]; rows: string[][] }
  | { type: "progress"; value: number; max: number; label: string | null }
  | { type: "divider" }
  | { type: "actions"; buttons: ProjectCardButton[] };

export type ProjectNotice =
  | { kind: "status"; title: string; steps: ProjectStep[] }
  | {
      kind: "activity";
      tool: string | null;
      text: string;
      detail: string | null;
      threadId: string | null;
    }
  | { kind: "decision"; decision: ProjectDecision; outcome: string | null }
  | { kind: "routed"; threadId: string | null; messageIds: string[] }
  | { kind: "thread-started"; threadId: string | null }
  | {
      kind: "card";
      text: string;
      blocks: ProjectCardBlock[];
      open: boolean;
      decisionThreadId: string | null;
    }
  | { kind: "error"; text: string }
  | { kind: "text"; text: string }
  | { kind: "hidden" };

export type ProjectMessage = {
  id: string;
  threadId: string;
  clientMessageId: string | null;
  authorAccountId: string | null;
  sessionId: string | null;
  body: string;
  notice: ProjectNotice | null;
  createdAt: string;
  editedAt: string | null;
  inTimeline: boolean;
  inReplyToId: string | null;
  isThread: boolean;
  displayName: string | null;
  preview: string | null;
  replyCount: number;
  lastReplyAt: string | null;
  threadStatus: ProjectThreadStatus | null;
  resolvedAt: string | null;
  remindAt: string | null;
  startFailed: boolean;
  hasUnread: boolean;
  sessions: ProjectSession[];
  files: ProjectFile[];
  attachments: ProjectAttachment[];
  reactions: ProjectReaction[];
};

export type ProjectTimeline = { messages: ProjectMessage[]; nextCursor: string | null };
export type ProjectThreadRoots = { threads: ProjectMessage[]; truncated: boolean };

export type ProjectPullRequest = {
  url: string;
  title: string;
  repository: string;
  number: number;
  state: string;
  additions: number | null;
  deletions: number | null;
  threadId: string | null;
  updatedAt: string | null;
};

export type ProjectArtifact = {
  id: string;
  title: string;
  url: string;
  updatedAt: string | null;
  threadIds: string[];
};

export type ProjectFileEntry = {
  path: string;
  isDirectory: boolean;
  sizeBytes: number | null;
  createdAt: string | null;
};
export type ProjectFileListing = { entries: ProjectFileEntry[]; truncated: boolean };
export type ProjectFilePreview =
  | { filename: string; kind: "text"; content: string; truncated: boolean }
  | { filename: string; kind: "unsupported" };

export type ProjectRoutine = {
  id: string;
  name: string;
  schedule: string;
  enabled: boolean;
  nextRunAt: string | null;
  lastRunAt: string | null;
};

export type ProjectSettings = {
  instructions: string | null;
  model: string | null;
  repositories: string[];
  memoryEnabled: boolean;
};

export type ProjectSent = {
  messageId: string;
  threadId: string | null;
  createdAt: string | null;
  blocked: string | null;
};
export type ProjectChoice = { optionIndex: number } | { skip: true };

export type ProjectsApi = {
  list(input: Record<string, never>): Promise<ProjectSummary[]>;
  timeline(input: { projectId: string; cursor: string | null }): Promise<ProjectTimeline>;
  threadRoots(input: { projectId: string }): Promise<ProjectThreadRoots>;
  thread(input: { projectId: string; threadId: string }): Promise<ProjectMessage[]>;
  pullRequests(input: { projectId: string }): Promise<ProjectPullRequest[]>;
  artifacts(input: { projectId: string }): Promise<ProjectArtifact[]>;
  files(input: { projectId: string }): Promise<ProjectFileListing>;
  openFile(input: { projectId: string; path: string }): Promise<ProjectFilePreview>;
  openOutput(input: { projectId: string; outputId: string }): Promise<ProjectFilePreview>;
  routines(input: { projectId: string }): Promise<ProjectRoutine[]>;
  settings(input: { projectId: string }): Promise<ProjectSettings>;
  send(input: {
    projectId: string;
    threadId: string | null;
    body: string;
    clientMessageId: string;
  }): Promise<ProjectSent>;
  choose(input: {
    projectId: string;
    decisionId: string;
    choice: ProjectChoice;
  }): Promise<{ alreadyDecided: boolean }>;
  press(input: {
    projectId: string;
    messageId: string;
    actionId: string;
    pressId: string;
  }): Promise<null>;
  updateThread(input: {
    projectId: string;
    threadId: string;
    resolved?: boolean;
    displayName?: string;
  }): Promise<ProjectMessage>;
  markRead(input: {
    projectId: string;
    threadId: string | null;
    lastReadMessageId: string | null;
    unread: boolean;
  }): Promise<null>;
};

export const PROJECTS_METHODS = [
  "list",
  "timeline",
  "threadRoots",
  "thread",
  "pullRequests",
  "artifacts",
  "files",
  "openFile",
  "openOutput",
  "routines",
  "settings",
  "send",
  "choose",
  "press",
  "updateThread",
  "markRead",
] as const satisfies readonly (keyof ProjectsApi)[];
export type ProjectsMethod = (typeof PROJECTS_METHODS)[number];

export type ProjectEvent = { projectId: string } & (
  | { type: "message"; message: ProjectMessage }
  | { type: "changed"; threadId: string | null }
  | { type: "activity"; sessionId: string; threadId: string | null; working: boolean }
  | { type: "live"; live: boolean }
);

export type ProjectsStart = { projectId: string | null; iconFont: string | null };

export type ProjectsStatus = { state: "idle" | "working" | "blocked"; message: string | null };

export type ProjectsBridge = {
  start(): Promise<ProjectsStart>;
  call<M extends ProjectsMethod>(
    method: M,
    input: Parameters<ProjectsApi[M]>[0],
  ): Promise<Awaited<ReturnType<ProjectsApi[M]>>>;
  watch(projectId: string | null): void;
  subscribe(listener: (event: ProjectEvent) => void): () => void;
  onFocus(listener: (focused: boolean) => void): () => void;
  report(status: ProjectsStatus): void;
  open(url: string): void;
  copy(text: string): void;
  quit(): void;
};
