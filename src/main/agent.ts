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
import { ErrorMessageSchema } from "./util";

export type LaunchCommand = { command: string; args: string[]; env: Map<string, string> };
export type ResumeTarget = { kind: "session"; sessionId: string } | { kind: "latest" };

const chatGptPlans = new Map([
  ["ChatGPT Prolite", "ChatGPT Pro 100"],
  ["ChatGPT Pro", "ChatGPT Pro 200"],
  ["ChatGPT Promax", "ChatGPT Pro 500"],
]);

export function accountLabel(label: string) {
  return chatGptPlans.get(label) ?? label;
}

const AuthStatusSchema = z.object({
  state: z.string().optional(),
  accounts: z
    .array(
      z.object({
        label: z.string().transform(accountLabel).optional(),
        email: z.string().optional(),
        active: z.boolean().optional(),
      }),
    )
    .optional(),
});
const AuthRequiredSchema = z.object({ code: z.literal(-32000) });

const STDERR_TAIL_BYTES = 4000;
const CONTEXT_URI = "claudesaurus://display-guide";
const MAX_SESSION_PAGES = 20;
const NOT_SENT = "A message waiting for the last turn was not sent, since the chat changed.";
const STEER_METHOD = "_session/steering";

type SteerResponse = { outcome: "injected" | "promptRequired" | "startedNewTurn" };

export function createAgent(options: {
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
  handoff: string | null;
  modeCeiling: number | null;
  approvesEverything(): boolean;
  openTerminal(command: LaunchCommand, label: string): Promise<boolean> | null;
  openInBrowser(url: string): void;
  emit(message: MainMessage): void;
}) {
  const emit = (message: MainMessage) => {
    if (!disposed) options.emit(message);
  };
  const reportError = (message: string, fatal = false) => emit({ type: "error", fatal, message });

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
  let handoff = options.handoff;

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
    spawned.on("error", (error) =>
      reportError(`Could not start ${agent.name}: ${error.message}`, true),
    );
    spawned.on("exit", (code, signal) => {
      if (disposed) return;
      cancelPendingPrompts();
      const reason = signal ? `signal ${signal}` : `code ${code}`;
      const detail = stderrTail.trim().split("\n").slice(-6).join("\n");
      reportError(`${agent.name} exited (${reason}).${detail ? `\n${detail}` : ""}`, true);
    });

    const app = client({ name: "claudesaurus" })
      .onNotification(methods.client.session.update, ({ params }) => {
        if (params.sessionId === sessionId) emit({ type: "update", update: params.update });
      })
      .onRequest(methods.client.session.requestPermission, ({ params, signal }) => {
        const allow = options.approvesEverything()
          ? (params.options.find((o) => o.kind === "allow_once") ??
            params.options.find((o) => o.kind === "allow_always"))
          : isAutoAllowed(params.toolCall)
            ? params.options.find((o) => o.kind === "allow_once")
            : undefined;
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
          const toolCallId = ("toolCallId" in params && params.toolCallId) || null;
          return askUser(
            { kind: "form", toolCallId, message: params.message, form: params.requestedSchema },
            signal,
          );
        }
        if (
          isUrlRequest(params) &&
          URL.canParse(params.url) &&
          ["http:", "https:"].includes(new URL(params.url).protocol)
        ) {
          const toolCallId = ("toolCallId" in params && params.toolCallId) || null;
          return askUser(
            {
              kind: "link",
              toolCallId,
              message: params.message,
              url: params.url,
              elicitationId: params.elicitationId,
            },
            signal,
          );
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
        const identity = AuthStatusSchema.safeParse(params).data;
        if (identity?.state === "unauthenticated") emit({ type: "signedOut" });
        const accounts = identity?.accounts ?? [];
        const account = accounts.find((a) => a.active) ?? accounts[0];
        if (account)
          emit({
            type: "account",
            account: { label: account.label ?? agent.name, email: account.email ?? null },
          });
      });

    connection = app.connect(agentStream(spawned));
    return connection;
  }

  const systemPrompt: SystemPrompt = {
    mode: "append",
    content: [{ type: "text", text: options.systemPromptAppend }],
  };
  const sessionMeta = {
    claudeCode: { options: { allowedTools: [...AUTO_ALLOWED].map((t) => `${CLAUDE_PREFIX}${t}`) } },
  };
  const baseSession = () => ({
    cwd: options.cwd,
    mcpServers: options.mcpServers,
    _meta: sessionMeta,
  });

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

  async function finishSession(configOptions: SessionConfigOption[]) {
    let current = configOptions;
    const { applied, skipped } = pickStartupConfig(options.startupConfig, current);
    for (const { configId, value } of applied)
      current = (await setConfig(configId, value)) ?? current;
    if (!options.startupConfig.has("mode") && options.defaultMode === "auto") {
      const picked = autoMode(current, options.modeCeiling);
      if (picked) current = (await setConfig(picked.configId, picked.value)) ?? current;
    }
    const capped = options.modeCeiling === null ? null : modeWithin(current, options.modeCeiling);
    if (capped) await setConfig(capped.configId, capped.value);
    if (skipped.length > 0) {
      reportError(`${agent.name} has no setting for ${skipped.map((n) => `--${n}`).join(", ")}.`);
    }
    const text = firstPrompt;
    firstPrompt = null;
    if (text !== null) {
      emit({ type: "userMessage", text, images: [] });
      void prompt(text, []);
    }
  }

  async function openSession(active: ClientConnection, id?: string) {
    const extra = features.systemPrompt ? { systemPrompt } : {};
    if (id) {
      announce(id, [], true);
      const session = await active.agent.request(methods.agent.session.load, {
        sessionId: id,
        ...baseSession(),
        ...extra,
      });
      emit({ type: "historyLoaded" });
      emit({ type: "configOptions", configOptions: session.configOptions ?? [] });
      await finishSession(session.configOptions ?? []);
    } else {
      const session = await active.agent.request(methods.agent.session.new, {
        ...baseSession(),
        ...extra,
      });
      announce(session.sessionId, session.configOptions ?? [], false);
      await finishSession(session.configOptions ?? []);
    }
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

  function showAuth(status: string | null, command: string | null = null) {
    auth = {
      methods: authMethods.map((m) => ({
        id: m.id,
        name: m.name,
        description: m.description ?? null,
        kind: "type" in m && m.type === "terminal" ? "terminal" : "agent",
      })),
      status,
      command,
    };
    emit({ type: "auth", auth });
  }

  async function openFirst(active: ClientConnection) {
    try {
      let id: string | null = null;
      if (options.resume) {
        if (!features.resume) {
          reportError(`${agent.name} cannot reopen past sessions, so this is a new one.`);
        } else {
          id =
            options.resume.kind === "session"
              ? options.resume.sessionId
              : ((await pastSessions(active))[0]?.sessionId ?? null);
        }
      }
      await openSession(active, id ?? undefined);
    } catch (error) {
      if (!AuthRequiredSchema.safeParse(error).success || authMethods.length === 0) throw error;
      showAuth(auth ? `Still not signed in: ${ErrorMessageSchema.parse(error)}` : null);
    }
  }

  function promptBlocks(text: string, images: PromptImage[]) {
    const blocks: ContentBlock[] = images.map((image) => ({ type: "image", ...image }));
    const carried = handoff !== null && !text.startsWith("/") ? handoff : "";
    if (carried) handoff = null;
    if (carried || text) blocks.push({ type: "text", text: carried + text });
    if (contextPending) {
      contextPending = false;
      const guide = options.systemPromptAppend;
      blocks.unshift(
        features.embeddedContext
          ? {
              type: "resource",
              resource: { uri: CONTEXT_URI, mimeType: "text/markdown", text: guide },
            }
          : { type: "text", text: `${guide}\n\n---\n\n` },
      );
    }
    return blocks;
  }

  function prompt(text: string, images: PromptImage[]) {
    if (!connection || !sessionId) return Promise.resolve();
    const active = connection;
    const id = sessionId;
    const blocks = promptBlocks(text, images);
    turns = turns.then(async () => {
      if (id !== sessionId) {
        reportError(NOT_SENT);
        return;
      }
      emit({ type: "turnStarted", sessionId: id });
      try {
        const res = await active.agent.request(methods.agent.session.prompt, {
          sessionId: id,
          prompt: blocks,
        });
        emit({ type: "turnEnded", sessionId: id, stopReason: res.stopReason });
      } catch (error) {
        reportError(ErrorMessageSchema.parse(error));
        emit({ type: "turnEnded", sessionId: id, stopReason: "error" });
      }
    });
    return turns;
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
      reportError(`Could not change ${configId}: ${ErrorMessageSchema.parse(error)}`);
      return null;
    }
  }

  async function retryAuth() {
    if (!connection || !auth) return;
    showAuth("Trying again…");
    try {
      await openFirst(connection);
    } catch (error) {
      if (!disposed) showAuth(ErrorMessageSchema.parse(error));
    }
  }

  return {
    async start() {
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
        const initialized = await initialize(active);
        agentVersion = initialized.agentInfo?.version ?? "";
        features = agentFeatures(initialized);
        authMethods = initialized.authMethods ?? [];
        await openFirst(active);
      } catch (error) {
        reportError(
          `Could not start a ${agent.name} session: ${ErrorMessageSchema.parse(error)}`,
          true,
        );
      }
    },
    async authenticate(methodId: string) {
      const method = authMethods.find((c) => c.id === methodId);
      if (!connection || !launch || !method) return;
      if ("type" in method && method.type === "terminal") {
        const login = terminalLogin(launch, method);
        const finished = options.openTerminal(login, `${agent.name} sign-in`);
        if (!finished) {
          showAuth(
            "Run this in a terminal to sign in, then choose Try again.",
            shellCommand(login),
          );
          return;
        }
        showAuth("Sign in in the pane that opened below this one. This carries on when it closes.");
        if (await finished) await retryAuth();
        else if (!disposed) showAuth("The sign-in pane closed without signing in.");
        return;
      }
      showAuth(`Signing in with ${method.name}. Finish in the browser window that opens.`);
      try {
        await connection.agent.request(methods.agent.authenticate, { methodId });
        await openFirst(connection);
      } catch (error) {
        if (!disposed) showAuth(`Could not sign in: ${ErrorMessageSchema.parse(error)}`);
      }
    },
    retryAuth,
    prompt,
    async steer(text: string, images: PromptImage[]) {
      if (!connection || !sessionId || !features.steer) return;
      try {
        const res = await connection.agent.request<SteerResponse>(STEER_METHOD, {
          sessionId,
          prompt: promptBlocks(text, images),
          _meta: { steering: { idleBehavior: "promptRequired" } },
        });
        if (res.outcome === "promptRequired") await prompt(text, images);
      } catch (error) {
        reportError(ErrorMessageSchema.parse(error));
      }
    },
    async cancel() {
      if (!connection || !sessionId) return;
      cancelPendingPrompts();
      await connection.agent.notify(methods.agent.session.cancel, { sessionId });
    },
    resolvePermission(requestId: string, optionId: string | null) {
      const resolve = pendingPermissions.get(requestId);
      if (!resolve) return;
      pendingPermissions.delete(requestId);
      resolve({
        outcome: optionId === null ? { outcome: "cancelled" } : { outcome: "selected", optionId },
      });
      emit({ type: "permissionClosed", requestId });
    },
    answerQuestion(requestId: string, answer: QuestionAnswer) {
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
      if (pending.asked.kind === "link" && answer.action === "accept") {
        options.openInBrowser(pending.asked.url);
        openedLinkRequests.set(pending.asked.elicitationId, requestId);
        pending.resolve(answer);
        return;
      }
      pending.resolve(answer);
      emit({ type: "questionClosed", requestId });
    },
    setConfig,
    async newSession() {
      if (!connection) return;
      handoff = null;
      cancelPendingPrompts();
      try {
        await openSession(connection);
      } catch (error) {
        reportError(`Could not start a new session: ${ErrorMessageSchema.parse(error)}`);
      }
    },
    async listSessions() {
      if (!connection) return;
      try {
        emit({ type: "sessions", sessions: await pastSessions(connection) });
      } catch (error) {
        emit({ type: "sessions", sessions: [] });
        reportError(`Could not list sessions: ${ErrorMessageSchema.parse(error)}`);
      }
    },
    async resume(id: string) {
      if (!connection) return;
      handoff = null;
      cancelPendingPrompts();
      try {
        await openSession(connection, id);
      } catch (error) {
        reportError(`Could not open session ${id}: ${ErrorMessageSchema.parse(error)}`);
      }
    },
    dispose() {
      disposed = true;
      cancelPendingPrompts();
      connection?.close();
      child?.kill();
    },
  };
}

export type Agent = ReturnType<typeof createAgent>;

function agentStream(child: ChildProcessWithoutNullStreams) {
  return ndJsonStream(
    Writable.toWeb(child.stdin),
    // SAFETY: stdout has no encoding set, so the stream it becomes yields Buffers, which are
    // Uint8Arrays; Node types the web stream's chunks as `any`.
    Readable.toWeb(child.stdout) as ReadableStream<Uint8Array>,
  );
}

function initialize(connection: ClientConnection) {
  return connection.agent.request(methods.agent.initialize, {
    protocolVersion: 1,
    clientInfo: { name: "claudesaurus", title: "Claudesaurus", version: "0.1.0" },
    clientCapabilities: CLIENT_CAPABILITIES,
  });
}

export async function verifyLaunch(
  command: LaunchCommand,
  env: NodeJS.ProcessEnv,
  catalogCwd?: string,
) {
  const child = spawn(command.command, command.args, {
    env: { ...env, ...Object.fromEntries(command.env) },
  });
  child.stderr.resume();
  let signedOut = false;
  const connection = client({ name: "claudesaurus" })
    .onNotification("*", ({ method, params }) => {
      if (method === "auth/status_update")
        signedOut = AuthStatusSchema.safeParse(params).data?.state === "unauthenticated";
    })
    .connect(agentStream(child));
  const timeout = setTimeout(() => child.kill(), catalogCwd ? 15000 : 120_000);
  try {
    const stopped = new Promise<never>((_, reject) => {
      child.once("error", reject);
      child.once("exit", () => reject(new Error("Connector stopped during initialization.")));
    });
    const initialized = await Promise.race([initialize(connection), stopped]);
    if (catalogCwd) {
      const session = await Promise.race([
        connection.agent.request(methods.agent.session.new, { cwd: catalogCwd, mcpServers: [] }),
        stopped,
      ]);
      const status = z
        .object({ auth: z.object({ status: z.object({}) }) })
        .safeParse(initialized.agentCapabilities);
      if (status.success) {
        const identity = await Promise.race([connection.agent.request("auth/status", {}), stopped]);
        if (AuthStatusSchema.parse(identity).state !== "authenticated") return [];
      }
      return signedOut ? [] : (session.configOptions ?? []);
    }
    return [];
  } finally {
    clearTimeout(timeout);
    connection.close();
    child.kill();
  }
}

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

export function isAutoAllowed(toolCall: ToolCallUpdate) {
  const claude = ClaudeToolMetaSchema.safeParse(toolCall._meta);
  const tool = claude.success
    ? claude.data.claudeCode.toolName.startsWith(CLAUDE_PREFIX)
      ? claude.data.claudeCode.toolName.slice(CLAUDE_PREFIX.length)
      : null
    : (() => {
        const mcp = McpToolMetaSchema.safeParse(toolCall._meta);
        if (mcp.success) return mcp.data.mcp.server === "claudesaurus" ? mcp.data.mcp.tool : null;
        return TITLE_PATTERN.exec(toolCall.title ?? "")?.[1] ?? null;
      })();
  return tool !== null && AUTO_ALLOWED.has(tool);
}

const CLIENT_CAPABILITIES: ClientCapabilities = {
  fs: { readTextFile: false, writeTextFile: false },
  terminal: false,
  auth: { terminal: true },
  elicitation: { form: {}, url: {} },
  session: { notices: {}, compaction: {}, promptSuggestions: {} },
  _meta: { terminal_output: true },
};

function isFormRequest(
  r: CreateElicitationRequest,
): r is Extract<CreateElicitationRequest, { mode: "form" }> {
  return r.mode === "form" && "requestedSchema" in r;
}

function isUrlRequest(
  r: CreateElicitationRequest,
): r is Extract<CreateElicitationRequest, { mode: "url" }> {
  return r.mode === "url" && "url" in r && "elicitationId" in r;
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

const quoted = (word: string) => `'${word.replaceAll("'", "'\\''")}'`;
const shellWord = (word: string) => (/^[\w@%+=:,./-]+$/.test(word) ? word : quoted(word));

export function shellCommand(command: LaunchCommand) {
  const program = command.command.includes("=")
    ? quoted(command.command)
    : shellWord(command.command);
  const words = [program, ...command.args.map(shellWord)];
  const vars = [...command.env];
  return vars.every(([name]) => /^[A-Za-z_][A-Za-z0-9_]*$/.test(name))
    ? [...vars.map(([k, v]) => `${k}=${shellWord(v)}`), ...words].join(" ")
    : ["env", ...vars.map(([k, v]) => shellWord(`${k}=${v}`)), ...words].join(" ");
}
