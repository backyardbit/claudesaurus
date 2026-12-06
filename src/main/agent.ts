import { type ChildProcessWithoutNullStreams, spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { Readable, Writable } from "node:stream";
import {
  type AuthMethod,
  type ClientConnection,
  type ContentBlock,
  type CreateElicitationRequest,
  client,
  type ListSessionsResponse,
  type McpServer,
  methods,
  ndJsonStream,
  type PermissionOption,
  type RequestPermissionResponse,
  type SessionConfigOption,
  type SessionInfo,
  type SystemPrompt,
  type ToolCallUpdate,
} from "@agentclientprotocol/sdk";
import type { ClientCapabilities } from "@agentclientprotocol/sdk/unstable";
import { z } from "zod";
import type {
  AgentFeatures,
  AgentIdentity,
  Ask,
  AuthChoice,
  AuthRequest,
  MainMessage,
  PastSession,
  PromptImage,
  QuestionAnswer,
} from "../shared/protocol";
import {
  CURSOR_QUESTION_METHOD,
  CursorQuestionSchema,
  cursorAsk,
  cursorReply,
  GROK_QUESTION_METHOD,
  GrokQuestionSchema,
  grokAsk,
  grokReply,
} from "./agentQuestions";
import { GrokNotificationSchema, grokMessage } from "./background";
import { agentFeatures, pickStartupConfig } from "./capabilities";
import { autoMode, modeWithin } from "./modes";
import type { Settings } from "./settings";

export type LaunchCommand = { command: string; args: string[]; env: Map<string, string> };

export type AgentOptions = {
  cwd: string;
  env: NodeJS.ProcessEnv;
  agent: AgentIdentity;
  prepare(report: (detail: string) => void): Promise<{ name: string; launch: LaunchCommand }>;
  startupConfig: ReadonlyMap<string, string>;
  defaultMode: Settings["mode"];
  resume: ResumeTarget | null;
  systemPromptAppend: string;
  mcpServers: McpServer[];
  firstPrompt: string | null;
  modeCeiling: number | null;
  openTerminal(command: LaunchCommand, label: string): Promise<boolean> | null;
  openInBrowser(url: string): void;
  emit(message: MainMessage): void;
};

export type ResumeTarget = { kind: "session"; sessionId: string } | { kind: "latest" };

const AuthStatusSchema = z.object({
  accounts: z
    .array(
      z.object({
        label: z.string().optional(),
        email: z.string().optional(),
        active: z.boolean().optional(),
      }),
    )
    .optional(),
});

const STDERR_TAIL_BYTES = 4000;

const AUTH_REQUIRED = -32000;

const AuthRequiredSchema = z.object({ code: z.literal(AUTH_REQUIRED) });

const CONTEXT_URI = "claudesaurus://display-guide";

const MAX_SESSION_PAGES = 20;

const NOT_SENT = "A message waiting for the last turn was not sent, since the chat changed.";

const STEER_METHOD = "_session/steering";

type SteerResponse = { outcome: "injected" | "promptRequired" | "startedNewTurn" };

const ErrorMessageSchema = z.union([
  z.object({ message: z.string() }).transform(({ message }) => message),
  z.unknown().transform(String),
]);

export function createAgent(options: AgentOptions) {
  function emit(message: MainMessage) {
    if (!disposed) options.emit(message);
  }
  let child: ChildProcessWithoutNullStreams | null = null;
  let connection: ClientConnection | null = null;
  let sessionId: string | null = null;
  const agent = { ...options.agent };
  let agentVersion = "";
  let features: AgentFeatures = {
    resume: false,
    steer: false,
    systemPrompt: false,
    embeddedContext: false,
  };
  let launch: LaunchCommand | null = null;
  let authMethods: AuthMethod[] = [];
  let auth: AuthRequest | null = null;
  let contextPending = false;
  let stderrTail = "";
  let disposed = false;
  const pendingPermissions = new Map<string, (response: RequestPermissionResponse) => void>();
  const pendingQuestions = new Map<
    string,
    { asked: Ask; resolve: (answer: QuestionAnswer) => void }
  >();
  const openedLinkRequests = new Map<string, string>();
  let turns = Promise.resolve();
  let firstPrompt = options.firstPrompt;

  function cancelPendingPrompts() {
    for (const [requestId, resolve] of pendingPermissions) {
      resolve({ outcome: { outcome: "cancelled" } });
      emit({ type: "permissionClosed", requestId });
    }
    pendingPermissions.clear();
    for (const [requestId, { resolve }] of pendingQuestions) {
      resolve({ action: "cancel" });
      emit({ type: "questionClosed", requestId });
    }
    pendingQuestions.clear();
    for (const requestId of openedLinkRequests.values())
      emit({ type: "questionClosed", requestId });
    openedLinkRequests.clear();
  }

  function askUser(asked: Ask, signal: AbortSignal) {
    const requestId = randomUUID();
    return new Promise<QuestionAnswer>((resolve) => {
      pendingQuestions.set(requestId, { asked, resolve });
      signal.addEventListener("abort", () => {
        if (!pendingQuestions.delete(requestId)) return;
        resolve({ action: "cancel" });
        emit({ type: "questionClosed", requestId });
      });
      emit({ type: "question", question: { requestId, ...asked } });
    });
  }

  function connect(command: LaunchCommand) {
    const spawned = spawn(command.command, command.args, {
      cwd: options.cwd,
      env: { ...options.env, ...Object.fromEntries(command.env) },
      stdio: ["pipe", "pipe", "pipe"],
    });
    child = spawned;
    spawned.stderr.setEncoding("utf8");
    spawned.stderr.on("data", (chunk: string) => {
      stderrTail = (stderrTail + chunk).slice(-STDERR_TAIL_BYTES);
    });
    spawned.on("error", (error) => {
      if (disposed) return;
      emit({
        type: "error",
        fatal: true,
        message: `Could not start ${agent.name}: ${error.message}`,
      });
    });
    spawned.on("exit", (code, signal) => {
      if (disposed) return;
      cancelPendingPrompts();
      const reason = signal ? `signal ${signal}` : `code ${code}`;
      const detail = stderrTail.trim().split("\n").slice(-6).join("\n");
      emit({
        type: "error",
        fatal: true,
        message: `${agent.name} exited (${reason}).${detail ? `\n${detail}` : ""}`,
      });
    });

    const app = client({ name: "claudesaurus" })
      .onNotification(methods.client.session.update, ({ params }) => {
        if (params.sessionId !== sessionId) return;
        emit({ type: "update", update: params.update });
      })
      .onRequest(methods.client.session.requestPermission, ({ params, signal }) => {
        const allow = isAutoAllowed(params.toolCall) ? allowOption(params.options) : null;
        if (allow) return { outcome: { outcome: "selected", optionId: allow.optionId } };
        const requestId = randomUUID();
        return new Promise<RequestPermissionResponse>((resolve) => {
          pendingPermissions.set(requestId, resolve);
          signal.addEventListener("abort", () => {
            if (!pendingPermissions.delete(requestId)) return;
            resolve({ outcome: { outcome: "cancelled" } });
            emit({ type: "permissionClosed", requestId });
          });
          emit({
            type: "permissionRequest",
            requestId,
            toolCall: params.toolCall,
            options: params.options,
          });
        });
      })
      .onRequest(methods.client.elicitation.create, ({ params, signal }) => {
        if (isFormRequest(params)) {
          const { message, requestedSchema: form } = params;
          return askUser({ kind: "form", toolCallId: toolCallOf(params), message, form }, signal);
        }
        if (isUrlRequest(params) && isWebUrl(params.url)) {
          const { message, url, elicitationId } = params;
          const toolCallId = toolCallOf(params);
          return askUser({ kind: "link", toolCallId, message, url, elicitationId }, signal);
        }
        return { action: "cancel" };
      })
      .onNotification(methods.client.elicitation.complete, ({ params }) => {
        const requestId = openedLinkRequests.get(params.elicitationId);
        if (requestId === undefined) return;
        openedLinkRequests.delete(params.elicitationId);
        emit({ type: "questionClosed", requestId });
      })
      .onRequest(GROK_QUESTION_METHOD, GrokQuestionSchema, async ({ params, signal }) =>
        grokReply(params, await askUser(grokAsk(params), signal)),
      )
      .onRequest(CURSOR_QUESTION_METHOD, CursorQuestionSchema, async ({ params, signal }) =>
        cursorReply(params, await askUser(cursorAsk(params), signal)),
      )
      .onNotification("*", ({ method, params }) => {
        const grok = GrokNotificationSchema.safeParse({ method, params });
        const task = grok.success ? grokMessage(grok.data, sessionId) : null;
        if (task) emit(task);
        if (method !== "auth/status_update") return;
        const status = AuthStatusSchema.safeParse(params);
        const accounts = (status.success && status.data.accounts) || [];
        const account = accounts.find((candidate) => candidate.active) ?? accounts[0];
        if (!account) return;
        emit({
          type: "account",
          account: { label: account.label ?? agent.name, email: account.email ?? null },
        });
      });

    const stream = ndJsonStream(
      Writable.toWeb(spawned.stdin),
      // SAFETY: stdout has no encoding set, so the stream it becomes yields Buffers, which are
      // Uint8Arrays; Node types the web stream's chunks as `any`.
      Readable.toWeb(spawned.stdout) as ReadableStream<Uint8Array>,
    );
    connection = app.connect(stream);
    return connection;
  }

  const systemPrompt: SystemPrompt = {
    mode: "append",
    content: [{ type: "text", text: options.systemPromptAppend }],
  };

  function announce(id: string, configOptions: SessionConfigOption[], loadingHistory: boolean) {
    sessionId = id;
    auth = null;
    contextPending = !features.systemPrompt;
    emit({
      type: "session",
      session: {
        sessionId: id,
        cwd: options.cwd,
        agent,
        agentVersion,
        features,
        configOptions,
        loadingHistory,
      },
    });
  }

  async function applyStartupConfig(configOptions: SessionConfigOption[]) {
    let current = configOptions;
    const { applied, skipped } = pickStartupConfig(options.startupConfig, current);
    for (const { configId, value } of applied) {
      current = (await setConfig(configId, value)) ?? current;
    }
    if (!options.startupConfig.has("mode") && options.defaultMode === "auto") {
      const picked = autoMode(current, options.modeCeiling);
      if (picked) current = (await setConfig(picked.configId, picked.value)) ?? current;
    }
    const capped = options.modeCeiling === null ? null : modeWithin(current, options.modeCeiling);
    if (capped) await setConfig(capped.configId, capped.value);
    if (skipped.length === 0) return;
    const flags = skipped.map((name) => `--${name}`).join(", ");
    emit({ type: "error", fatal: false, message: `${agent.name} has no setting for ${flags}.` });
  }

  function promptFields() {
    return features.systemPrompt ? { systemPrompt } : {};
  }

  const sessionMeta = {
    claudeCode: {
      options: { allowedTools: [...AUTO_ALLOWED].map((tool) => `${CLAUDE_PREFIX}${tool}`) },
    },
  };

  async function openSession(active: ClientConnection) {
    const session = await active.agent.request(methods.agent.session.new, {
      cwd: options.cwd,
      mcpServers: options.mcpServers,
      ...promptFields(),
      _meta: sessionMeta,
    });
    announce(session.sessionId, session.configOptions ?? [], false);
    await applyStartupConfig(session.configOptions ?? []);
    sendFirstPrompt();
  }

  function sendFirstPrompt() {
    const text = firstPrompt;
    firstPrompt = null;
    if (text === null) return;
    emit({ type: "userMessage", text, images: [] });
    void prompt(text, []);
  }

  async function loadSession(active: ClientConnection, id: string) {
    announce(id, [], true);
    const session = await active.agent.request(methods.agent.session.load, {
      sessionId: id,
      cwd: options.cwd,
      mcpServers: options.mcpServers,
      ...promptFields(),
      _meta: sessionMeta,
    });
    emit({ type: "historyLoaded" });
    emit({ type: "configOptions", configOptions: session.configOptions ?? [] });
    await applyStartupConfig(session.configOptions ?? []);
    sendFirstPrompt();
  }

  async function pastSessions(active: ClientConnection): Promise<PastSession[]> {
    const sessions: SessionInfo[] = [];
    let cursor: string | null = null;
    for (let page = 0; page < MAX_SESSION_PAGES; page += 1) {
      const listed: ListSessionsResponse = await active.agent.request(methods.agent.session.list, {
        cwd: options.cwd,
        cursor,
      });
      sessions.push(...listed.sessions);
      cursor = listed.nextCursor ?? null;
      if (!cursor) break;
    }
    return sessions
      .map(({ sessionId, title, updatedAt }) => ({
        sessionId,
        title: title ?? null,
        updatedAt: updatedAt ?? null,
      }))
      .toSorted((a, b) => (b.updatedAt ?? "").localeCompare(a.updatedAt ?? ""));
  }

  async function latestSessionId(active: ClientConnection) {
    return (await pastSessions(active))[0]?.sessionId ?? null;
  }

  async function resumeId(active: ClientConnection) {
    const { resume } = options;
    if (!resume) return null;
    if (!features.resume) {
      const message = `${agent.name} cannot reopen past sessions, so this is a new one.`;
      emit({ type: "error", fatal: false, message });
      return null;
    }
    return resume.kind === "session" ? resume.sessionId : await latestSessionId(active);
  }

  async function openFirst(active: ClientConnection) {
    try {
      const id = await resumeId(active);
      if (id) await loadSession(active, id);
      else await openSession(active);
    } catch (error) {
      if (!AuthRequiredSchema.safeParse(error).success || authMethods.length === 0) throw error;
      const status = auth ? `Still not signed in: ${ErrorMessageSchema.parse(error)}` : null;
      showAuth({ status, command: null });
    }
  }

  function showAuth(change: Omit<AuthRequest, "methods">) {
    auth = { methods: authMethods.map(authChoice), ...change };
    emit({ type: "auth", auth });
  }

  async function start() {
    emit({ type: "connecting", agent, detail: null });
    try {
      const prepared = await options.prepare((detail) =>
        emit({ type: "connecting", agent, detail }),
      );
      if (disposed) return;
      agent.name = prepared.name;
      launch = prepared.launch;
      emit({ type: "connecting", agent, detail: `Starting ${agent.name}…` });
      const active = connect(launch);
      const initialized = await active.agent.request(methods.agent.initialize, {
        protocolVersion: 1,
        clientInfo: { name: "claudesaurus", title: "Claudesaurus", version: "0.1.0" },
        clientCapabilities: CLIENT_CAPABILITIES,
      });
      agentVersion = initialized.agentInfo?.version ?? "";
      features = agentFeatures(initialized);
      authMethods = initialized.authMethods ?? [];
      await openFirst(active);
    } catch (error) {
      if (disposed) return;
      emit({
        type: "error",
        fatal: true,
        message: `Could not start a ${agent.name} session: ${ErrorMessageSchema.parse(error)}`,
      });
    }
  }

  async function authenticate(methodId: string) {
    const method = authMethods.find((candidate) => candidate.id === methodId);
    if (!connection || !launch || !method) return;
    if ("type" in method && method.type === "terminal") {
      const login = terminalLogin(launch, method);
      const finished = options.openTerminal(login, `${agent.name} sign-in`);
      if (!finished) {
        showAuth({
          status: "Run this in a terminal to sign in, then choose Try again.",
          command: shellCommand(login),
        });
        return;
      }
      showAuth({
        status: "Sign in in the pane that opened below this one. This carries on when it closes.",
        command: null,
      });
      if (await finished) await retryAuth();
      else if (!disposed) {
        showAuth({ status: "The sign-in pane closed without signing in.", command: null });
      }
      return;
    }
    showAuth({
      status: `Signing in with ${method.name}. Finish in the browser window that opens.`,
      command: null,
    });
    try {
      await connection.agent.request(methods.agent.authenticate, { methodId });
      await openFirst(connection);
    } catch (error) {
      if (disposed) return;
      const status = `Could not sign in: ${ErrorMessageSchema.parse(error)}`;
      showAuth({ status, command: null });
    }
  }

  async function retryAuth() {
    if (!connection || !auth) return;
    showAuth({ status: "Trying again…", command: null });
    try {
      await openFirst(connection);
    } catch (error) {
      if (disposed) return;
      showAuth({ status: ErrorMessageSchema.parse(error), command: null });
    }
  }

  function contextBlock(): ContentBlock {
    const text = options.systemPromptAppend;
    if (!features.embeddedContext) return { type: "text", text: `${text}\n\n---\n\n` };
    return { type: "resource", resource: { uri: CONTEXT_URI, mimeType: "text/markdown", text } };
  }

  function promptBlocks(text: string, images: PromptImage[]) {
    const blocks: ContentBlock[] = images.map((image) => ({ type: "image", ...image }));
    if (text) blocks.push({ type: "text", text });
    if (contextPending) {
      contextPending = false;
      blocks.unshift(contextBlock());
    }
    return blocks;
  }

  async function runTurn(active: ClientConnection, id: string, prompt: ContentBlock[]) {
    if (id !== sessionId) {
      emit({ type: "error", fatal: false, message: NOT_SENT });
      return;
    }
    emit({ type: "turnStarted", sessionId: id });
    try {
      const response = await active.agent.request(methods.agent.session.prompt, {
        sessionId: id,
        prompt,
      });
      emit({ type: "turnEnded", sessionId: id, stopReason: response.stopReason });
    } catch (error) {
      emit({ type: "error", fatal: false, message: ErrorMessageSchema.parse(error) });
      emit({ type: "turnEnded", sessionId: id, stopReason: "error" });
    }
  }

  function prompt(text: string, images: PromptImage[]) {
    if (!connection || !sessionId) return Promise.resolve();
    const active = connection;
    const id = sessionId;
    const blocks = promptBlocks(text, images);
    turns = turns.then(() => runTurn(active, id, blocks));
    return turns;
  }

  async function steer(text: string, images: PromptImage[]) {
    if (!connection || !sessionId || !features.steer) return;
    try {
      const response = await connection.agent.request<SteerResponse>(STEER_METHOD, {
        sessionId,
        prompt: promptBlocks(text, images),
        _meta: { steering: { idleBehavior: "promptRequired" } },
      });
      if (response.outcome === "promptRequired") await prompt(text, images);
    } catch (error) {
      emit({ type: "error", fatal: false, message: ErrorMessageSchema.parse(error) });
    }
  }

  async function cancel() {
    if (!connection || !sessionId) return;
    cancelPendingPrompts();
    await connection.agent.notify(methods.agent.session.cancel, { sessionId });
  }

  function resolvePermission(requestId: string, optionId: string | null) {
    const resolve = pendingPermissions.get(requestId);
    if (!resolve) return;
    pendingPermissions.delete(requestId);
    resolve({
      outcome: optionId === null ? { outcome: "cancelled" } : { outcome: "selected", optionId },
    });
    emit({ type: "permissionClosed", requestId });
  }

  function answerQuestion(requestId: string, answer: QuestionAnswer) {
    const pending = pendingQuestions.get(requestId);
    if (!pending) {
      for (const [elicitationId, opened] of openedLinkRequests) {
        if (opened !== requestId) continue;
        openedLinkRequests.delete(elicitationId);
        emit({ type: "questionClosed", requestId });
      }
      return;
    }
    pendingQuestions.delete(requestId);
    const { asked, resolve } = pending;
    if (asked.kind === "link" && answer.action === "accept") {
      options.openInBrowser(asked.url);
      openedLinkRequests.set(asked.elicitationId, requestId);
      resolve(answer);
      return;
    }
    resolve(answer);
    emit({ type: "questionClosed", requestId });
  }

  async function setConfig(configId: string, value: string | boolean) {
    if (!connection || !sessionId) return null;
    try {
      const response = await connection.agent.request(
        methods.agent.session.setConfigOption,
        value === true || value === false
          ? { sessionId, configId, type: "boolean", value }
          : { sessionId, configId, value },
      );
      emit({ type: "configOptions", configOptions: response.configOptions });
      return response.configOptions;
    } catch (error) {
      emit({
        type: "error",
        fatal: false,
        message: `Could not change ${configId}: ${ErrorMessageSchema.parse(error)}`,
      });
      return null;
    }
  }

  async function newSession() {
    if (!connection) return;
    cancelPendingPrompts();
    try {
      await openSession(connection);
    } catch (error) {
      emit({
        type: "error",
        fatal: false,
        message: `Could not start a new session: ${ErrorMessageSchema.parse(error)}`,
      });
    }
  }

  async function listSessions() {
    if (!connection) return;
    try {
      emit({ type: "sessions", sessions: await pastSessions(connection) });
    } catch (error) {
      emit({ type: "sessions", sessions: [] });
      emit({
        type: "error",
        fatal: false,
        message: `Could not list sessions: ${ErrorMessageSchema.parse(error)}`,
      });
    }
  }

  async function resume(id: string) {
    if (!connection) return;
    cancelPendingPrompts();
    try {
      await loadSession(connection, id);
    } catch (error) {
      emit({
        type: "error",
        fatal: false,
        message: `Could not open session ${id}: ${ErrorMessageSchema.parse(error)}`,
      });
    }
  }

  function dispose() {
    disposed = true;
    cancelPendingPrompts();
    connection?.close();
    child?.kill();
  }

  return {
    start,
    authenticate,
    retryAuth,
    prompt,
    steer,
    cancel,
    resolvePermission,
    answerQuestion,
    setConfig,
    newSession,
    listSessions,
    resume,
    dispose,
  };
}

export type Agent = ReturnType<typeof createAgent>;

const ClaudeToolMetaSchema = z.object({ claudeCode: z.object({ toolName: z.string() }) });

const McpToolMetaSchema = z.object({ mcp: z.object({ server: z.string(), tool: z.string() }) });

const AUTO_ALLOWED = new Set([
  "celebrate",
  "spawn_subagent",
  "list_subagents",
  "cancel_subagent",
  "message_subagent",
  "wait_for_background",
  "ask_parent",
]);

const CLAUDE_PREFIX = "mcp__claudesaurus__";

const TITLE_PATTERN = /^(?:mcp\.)?claudesaurus(?:: |_|\.)(\w+)$/;

function claudesaurusTool(toolCall: ToolCallUpdate) {
  const claude = ClaudeToolMetaSchema.safeParse(toolCall._meta);
  if (claude.success) {
    const { toolName } = claude.data.claudeCode;
    return toolName.startsWith(CLAUDE_PREFIX) ? toolName.slice(CLAUDE_PREFIX.length) : null;
  }
  const mcp = McpToolMetaSchema.safeParse(toolCall._meta);
  if (mcp.success) return mcp.data.mcp.server === "claudesaurus" ? mcp.data.mcp.tool : null;
  return TITLE_PATTERN.exec(toolCall.title ?? "")?.[1] ?? null;
}

export function isAutoAllowed(toolCall: ToolCallUpdate) {
  const tool = claudesaurusTool(toolCall);
  return tool !== null && AUTO_ALLOWED.has(tool);
}

type FormRequest = Extract<CreateElicitationRequest, { mode: "form" }>;

type UrlRequest = Extract<CreateElicitationRequest, { mode: "url" }>;

function isFormRequest(request: CreateElicitationRequest): request is FormRequest {
  return request.mode === "form" && "requestedSchema" in request;
}

function isUrlRequest(request: CreateElicitationRequest): request is UrlRequest {
  return request.mode === "url" && "url" in request && "elicitationId" in request;
}

function toolCallOf(request: FormRequest | UrlRequest) {
  return ("toolCallId" in request && request.toolCallId) || null;
}

function isWebUrl(url: string) {
  return URL.canParse(url) && ["http:", "https:"].includes(new URL(url).protocol);
}

const CLIENT_CAPABILITIES: ClientCapabilities = {
  fs: { readTextFile: false, writeTextFile: false },
  terminal: false,
  auth: { terminal: true },
  elicitation: { form: {}, url: {} },
  session: { notices: {}, compaction: {}, promptSuggestions: {} },
  _meta: { terminal_output: true },
};

function allowOption(permissionOptions: PermissionOption[]) {
  return permissionOptions.find((option) => option.kind === "allow_once") ?? null;
}

function authChoice(method: AuthMethod): AuthChoice {
  return {
    id: method.id,
    name: method.name,
    description: method.description ?? null,
    kind: "type" in method && method.type === "terminal" ? "terminal" : "agent",
  };
}

export function terminalLogin(
  launch: LaunchCommand,
  method: { args?: string[]; env?: { [name: string]: string } },
): LaunchCommand {
  return {
    command: launch.command,
    args: [...launch.args, ...(method.args ?? [])],
    env: new Map([...launch.env, ...Object.entries(method.env ?? {})]),
  };
}

const SHELL_NAME = /^[A-Za-z_][A-Za-z0-9_]*$/;

function quoted(word: string) {
  return `'${word.replaceAll("'", "'\\''")}'`;
}

function shellWord(word: string) {
  return /^[\w@%+=:,./-]+$/.test(word) ? word : quoted(word);
}

export function shellCommand(command: LaunchCommand) {
  const program = command.command.includes("=")
    ? quoted(command.command)
    : shellWord(command.command);
  const words = [program, ...command.args.map(shellWord)];
  const variables = [...command.env];
  if (variables.every(([name]) => SHELL_NAME.test(name))) {
    return [...variables.map(([name, value]) => `${name}=${shellWord(value)}`), ...words].join(" ");
  }
  return ["env", ...variables.map(([name, value]) => shellWord(`${name}=${value}`)), ...words].join(
    " ",
  );
}
