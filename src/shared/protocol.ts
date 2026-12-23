import type {
  CreateElicitationRequest,
  CreateElicitationResponse,
  PermissionOption,
  SessionConfigOption,
  StopReason,
  ToolCallUpdate,
} from "@agentclientprotocol/sdk";
import type { SessionUpdate } from "@agentclientprotocol/sdk/unstable";
import type { ProjectChoice } from "./projectIcons";

export type BashResult = { command: string; status: string; output: string };

export type Drawing = "tiles" | "patches";

export type PromptImage = { data: string; mimeType: string };

export type PastSession = { sessionId: string; title: string | null; updatedAt: string | null };

export type AccountInfo = { label: string; email: string | null };

export type AgentFeatures = {
  resume: boolean;
  steer: boolean;
  systemPrompt: boolean;
  embeddedContext: boolean;
};

export type AgentIdentity = { id: string; name: string };

export type AgentChoice = AgentIdentity & { version: string; description: string | null };

export type QuestionForm = Extract<CreateElicitationRequest, { mode: "form" }>["requestedSchema"];

export type Ask = { toolCallId: string | null; message: string } & (
  | { kind: "form"; form: QuestionForm }
  | { kind: "link"; url: string; elicitationId: string }
);

export type Question = Ask & { requestId: string };

export type QuestionAnswer = Extract<
  CreateElicitationResponse,
  { action: "accept" | "decline" | "cancel" }
>;

export type AuthChoice = {
  id: string;
  name: string;
  description: string | null;
  kind: "agent" | "terminal";
};

export type AuthRequest = {
  methods: AuthChoice[];
  status: string | null;
  command: string | null;
};

export type Connector = {
  id: string;
  name: string;
  version: string;
  cli: string | null;
  changes: string[];
  status: "current" | "available" | "installing" | "reconnect" | "failed";
  problem?: string;
};

export type ConnectorState = {
  connectors: Connector[];
  updatingAll: boolean;
  checking: boolean;
  problem: string | null;
};

export type SessionInfo = {
  sessionId: string;
  cwd: string;
  agent: AgentIdentity;
  agentVersion: string;
  features: AgentFeatures;
  configOptions: SessionConfigOption[];
  loadingHistory: boolean;
};

export type SubagentStatus =
  | "starting"
  | "working"
  | "blocked"
  | "asking"
  | "done"
  | "failed"
  | "cancelled"
  | "closed";

export type SubagentInfo = {
  id: string;
  agentId: string;
  agentName: string;
  title: string;
  status: SubagentStatus;
  activity: string | null;
  startedAt: number;
  endedAt: number | null;
  branch: string | null;
  host: string | null;
};

export type WorkflowState = "working" | "done" | "failed" | "stopped";

export type WorkflowStatus = "running" | "completed" | "failed" | "stopped";

export type WorkflowAgentReport = {
  label: string;
  phase: string | null;
  state: WorkflowState;
  startedAt: number | null;
  endedAt: number | null;
  tokens: number | null;
  toolCalls: number | null;
  activity: string | null;
  attempt: number;
};

export type WorkflowReport = {
  status: WorkflowStatus;
  name: string | null;
  description: string | null;
  phases: string[];
  startedAt: number | null;
  endedAt: number | null;
  agents: WorkflowAgentReport[];
};

export type BackgroundCommand = {
  id: string;
  command: string | null;
  description: string | null;
  startedAt: number;
  endedAt: number | null;
  exitCode: number | null;
  awaited: boolean;
};

export type Draft = {
  text: string;
  images: PromptImage[];
  recovered?: boolean;
  unconfirmed?: boolean;
};
export type ModelChoice = {
  agent: AgentIdentity;
  value: string;
  name: string;
  description: string | null;
};
export const modelKey = (m: ModelChoice) => JSON.stringify([m.agent.id, m.value]);

export type UiMessage =
  | { type: "backup"; queue: Draft[] }
  | { type: "edit"; text: string; images?: PromptImage[] }
  | { type: "caret"; x: number; y: number }
  | { type: "ready" }
  | { type: "runBash"; command: string }
  | { type: "cancelBash" }
  | { type: "prompt"; model?: ModelChoice; text: string; images: PromptImage[] }
  | { type: "steer"; text: string; images: PromptImage[] }
  | { type: "cancel" }
  | { type: "permission"; requestId: string; optionId: string | null }
  | { type: "answer"; requestId: string; answer: QuestionAnswer }
  | { type: "setConfig"; configId: string; value: string | boolean }
  | { type: "newSession" }
  | { type: "listSessions" }
  | { type: "resume"; sessionId: string }
  | { type: "listAgents" }
  | { type: "updateAll" }
  | { type: "checkConnectors" }
  | { type: "updateConnector"; agentId: string }
  | { type: "loadSpending"; range: import("./spending").RequestRange }
  | { type: "loadLimits"; force?: boolean }
  | { type: "listProjects" }
  | { type: "openProject"; projectId: string }
  | { type: "listModels" }
  | { type: "favorite"; key: string; enabled: boolean }
  | { type: "fork"; agentId: string; handoff: string }
  | { type: "authenticate"; methodId: string }
  | { type: "retryAuth" }
  | { type: "setDrawing"; drawing: Drawing }
  | { type: "copy"; text: string }
  | { type: "openLink"; url: string }
  | { type: "focusSubagent"; id: string }
  | { type: "looked" }
  | { type: "restart" }
  | { type: "quit" };

export type MainMessage =
  | { type: "signedOut" }
  | { type: "catalog"; models: ModelChoice[]; loading: boolean }
  | { type: "favorites"; keys: string[] }
  | { type: "modelFailed"; draft: Draft }
  | { type: "spending"; report: import("./spending").Spending }
  | { type: "limits"; report: import("./limits").UsageLimitsReport }
  | { type: "restoreDrafts"; queue: Draft[] }
  | { type: "connecting"; agent: AgentIdentity; detail: string | null }
  | { type: "auth"; auth: AuthRequest }
  | { type: "agents"; agents: AgentChoice[] }
  | { type: "connectors"; state: ConnectorState }
  | {
      type: "projects";
      projects: ProjectChoice[] | null;
      problem: string | null;
      iconFont: string | null;
    }
  | { type: "session"; session: SessionInfo }
  | { type: "account"; account: AccountInfo }
  | { type: "historyLoaded" }
  | { type: "inherited"; from: AgentIdentity; messages: MainMessage[] }
  | { type: "updateReady"; version: string }
  | { type: "draft"; text: string }
  | { type: "toast"; text: string }
  | { type: "celebrate"; pr: number | null }
  | { type: "subagents"; subagents: SubagentInfo[] }
  | { type: "background"; commands: BackgroundCommand[] }
  | { type: "workflowRun"; toolCallId: string; report: WorkflowReport }
  | { type: "backgroundTask"; toolCallId: string; taskId: string; command: string | null }
  | { type: "backgroundTaskEnded"; taskId: string; exitCode: number | null; output: string | null }
  | { type: "selfTurnEnded" }
  | { type: "sessions"; sessions: PastSession[] }
  | { type: "configOptions"; configOptions: SessionConfigOption[] }
  | { type: "bash"; id: string; command: string; result: BashResult | null }
  | { type: "userMessage"; text: string; images: PromptImage[] }
  | { type: "update"; update: SessionUpdate }
  | {
      type: "permissionRequest";
      requestId: string;
      toolCall: ToolCallUpdate;
      options: PermissionOption[];
    }
  | { type: "permissionClosed"; requestId: string }
  | { type: "question"; question: Question }
  | { type: "questionClosed"; requestId: string }
  | { type: "turnStarted"; sessionId: string }
  | { type: "turnEnded"; sessionId: string; stopReason: StopReason | "error" }
  | { type: "error"; message: string; fatal: boolean };

export const UI_CHANNEL = "claudesaurus:ui";
export const MAIN_CHANNEL = "claudesaurus:main";
export const SELECTION_CHANNEL = "claudesaurus:selection";

export type Bridge = {
  caret?(x: number, y: number): void;
  send(message: UiMessage): void;
  subscribe(listener: (message: MainMessage) => void): () => void;
};
