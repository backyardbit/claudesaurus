import fs from "node:fs";
import path from "node:path";
import { parseArgs } from "node:util";
import type { McpServer, SessionConfigOption } from "@agentclientprotocol/sdk";
import { z } from "zod";
import {
  MAIN_CHANNEL,
  type MainMessage,
  type PastSession,
  UI_CHANNEL,
  type UiMessage,
} from "../shared/protocol";
import { isLive, parentMessage } from "../shared/subagents";
import { type Agent, createAgent, type ResumeTarget } from "./agent";
import { createAutoClose } from "./autoClose";
import { backgroundInfo, createBackgroundWork, label } from "./background";
import {
  createChatSocket,
  publishSocket,
  sendToChat,
  socketOf,
  unpublishSocket,
} from "./chatSocket";
import { startDebugCapture } from "./debug";
import { agentChoices, openRexPane, prepareLaunch } from "./launch";
import { modeOption, modeRank } from "./modes";
import { openPage } from "./page";
import { agentName, resolveAgentId } from "./registry";
import { createReplayAgent } from "./replay";
import {
  createResumeReporter,
  OSC7577_TOKEN_ENV,
  ownerPid,
  type ResumeState,
  resumeCommand,
  takeResumeToken,
} from "./resume";
import { openInRexClient, openPullRequestPane, rexBlock, takeDraftFile } from "./rexPanes";
import { createSessionStore } from "./sessionStore";
import { loadSettings, saveSettings } from "./settings";
import { createStatusReporter } from "./status";
import {
  createSubagents,
  info,
  loadSubagents,
  type Subagent,
  saveSubagents,
  sessionFile,
} from "./subagents";
import { SUBAGENT_PROMPT_APPEND, SYSTEM_PROMPT_APPEND } from "./systemPrompt";
import { type ReadyUpdate, startAutoUpdater } from "./updater";

const cwd = process.cwd();
const resumeToken = takeResumeToken();

const GITHUB_PULL_REQUEST_URL = /^https:\/\/github\.com\/[^/]+\/[^/]+\/pull\/\d+/;

const RUNTIME_ENV_PREFIXES = ["ELECTRON_", "PIXEL_", "CHROME_"];

function agentEnv() {
  const env: NodeJS.ProcessEnv = {};
  for (const [key, value] of Object.entries(process.env)) {
    if (key === OSC7577_TOKEN_ENV) continue;
    if (RUNTIME_ENV_PREFIXES.some((prefix) => key.startsWith(prefix))) continue;
    env[key] = value;
  }
  return env;
}

const optionalString = z.string().optional().catch(undefined);

const FlagsSchema = z.object({
  model: optionalString,
  effort: optionalString,
  mode: optionalString,
  resume: optionalString,
  continue: z.boolean().optional().catch(undefined),
  agent: optionalString,
  "draft-file": optionalString,
  "prompt-file": optionalString,
  "result-file": optionalString,
  "parent-block": optionalString,
  "mode-ceiling": z.coerce.number().int().optional().catch(undefined),
});

const { values } = parseArgs({
  args: process.argv.slice(2),
  options: {
    model: { type: "string" },
    effort: { type: "string" },
    mode: { type: "string" },
    resume: { type: "string" },
    continue: { type: "boolean" },
    agent: { type: "string" },
    "draft-file": { type: "string" },
    "prompt-file": { type: "string" },
    "result-file": { type: "string" },
    "parent-block": { type: "string" },
    "mode-ceiling": { type: "string" },
  },
  strict: false,
});
const flags = FlagsSchema.parse(values);

let draft = takeDraftFile(flags["draft-file"]);
const firstPrompt = takeDraftFile(flags["prompt-file"]);

const chatSocket = createChatSocket((message) => {
  switch (message.type) {
    case "celebrate":
      emit(message);
      return undefined;
    case "spawnSubagent":
      return subagents.spawn(message);
    case "listSubagents":
      return subagents.describe();
    case "waitForBackground":
      return waitFor(message.ids, message.waiting);
    case "cancelSubagent":
      return subagents.cancel(message.id);
    case "askParent":
      return askParent(message.question);
    case "subagentQuestion":
      return subagents.receiveQuestion(message.from, message.question);
    case "messageSubagent":
      return subagents.message(message.id, message.text);
    case "parentMessage":
      autoClose?.answered();
      updates.push(parentMessage(message.text));
      if (canDeliver()) deliverUpdates();
      return "Delivered.";
    case "draft":
      if (pageReady) view.webContents.send(MAIN_CHANNEL, message satisfies MainMessage);
      else draft = message.text;
      return undefined;
  }
});

async function askParent(question: string) {
  const parent = flags["parent-block"];
  if (!parent || !rexBlock) throw new Error("You were not started as a subagent.");
  const socket = socketOf(parent);
  if (!socket) throw new Error("The agent that started you is not running any more.");
  const answer = await sendToChat(socket, { type: "subagentQuestion", from: rexBlock, question });
  autoClose?.asked();
  return answer ?? "Your question went to the agent that started you.";
}

if (rexBlock) publishSocket(rexBlock, chatSocket.path());

let subagentList: Subagent[] = [];

const background = createBackgroundWork({
  emit: (message) => emit(message),
  wake(text) {
    updates.push(text);
    if (canDeliver()) deliverUpdates();
  },
  holdChanged() {
    status.hold(background.held());
    autoClose?.consider();
  },
});

function canDeliver() {
  return !turnRunning || (canSteer && !background.inSelfTurn());
}

function waitFor(ids: string[], waiting: boolean) {
  const { matched, unmatched } = background.mark(ids, waiting);
  const known = background
    .candidates()
    .map((command) => `- ${command.taskId ?? command.id}: ${command.command ?? label(command)}`);
  const ended = matched.filter((command) => command.endedAt !== null);
  const parts: string[] = [];
  const waited = matched.filter((command) => command.endedAt === null);
  if (waited.length > 0) {
    parts.push(
      `${waiting ? "Waiting on" : "No longer waiting on"} ${waited.map(label).join(", ")}. ${waiting ? "You will be woken when each exits; do not sleep or poll." : ""}`.trim(),
    );
  }
  if (ended.length > 0) {
    parts.push(`Already finished: ${ended.map(label).join(", ")}. Read their output now.`);
  }
  if (unmatched.length > 0) {
    parts.push(
      known.length > 0
        ? `No running command matches ${unmatched.join(", ")}. Call this again with the command line exactly as you ran it, or with one of these ids:\n${known.join("\n")}`
        : `No running command matches ${unmatched.join(", ")}, and none is running.`,
    );
  }
  return parts.join("\n\n");
}

const autoClose = flags["result-file"]
  ? createAutoClose({
      busy: () =>
        !canResumeSession ||
        updates.length > 0 ||
        subagentList.some(isLive) ||
        background.held() !== null,
      close: () => quit(),
    })
  : null;

const subagents = createSubagents({
  cwd,
  defaultAgent: () => currentAgentId,
  currentModel: () => currentModel,
  modeCeiling: () => (currentMode === null ? null : modeRank(currentMode)),
  chatTitle: () => (sessionId ? (sessionStore.get(sessionId)?.title ?? null) : null),
  onChange(list) {
    subagentList = list;
    if (sessionId) saveSubagents(sessionId, list);
    emit({ type: "subagents", subagents: list.map(info) });
    autoClose?.consider();
  },
  onFinished(message) {
    updates.push(message);
    if (canDeliver()) deliverUpdates();
  },
});

let currentModel: string | null = null;
let currentMode: string | null = null;

function rememberModel(options: SessionConfigOption[]) {
  const model = options.find((option) => option.id === "model" || option.category === "model");
  if (model?.type === "select") currentModel = model.currentValue;
  currentMode = modeOption(options)?.currentValue ?? currentMode;
}

let updates: string[] = [];
let turnRunning = false;
let canSteer = false;

function deliverUpdates() {
  if (updates.length === 0 || !sessionId) return;
  const text = updates.join("\n\n");
  updates = [];
  emit({ type: "userMessage", text, images: [] });
  if (turnRunning) void agent.steer(text, []);
  else {
    background.promptStarting();
    void agent.prompt(text, []);
  }
}

let reply = "";
let replyEnded = false;

function recordReply(message: MainMessage) {
  const file = flags["result-file"];
  if (!file) return;
  if (message.type === "turnStarted") {
    reply = "";
    replyEnded = false;
  }
  if (message.type === "update" && message.update.sessionUpdate === "tool_call") replyEnded = true;
  if (message.type === "update" && message.update.sessionUpdate === "agent_message_chunk") {
    const { content } = message.update;
    if (content.type !== "text") return;
    if (replyEnded && content.text.trim()) {
      reply = "";
      replyEnded = false;
    }
    reply += content.text;
  }
  if (message.type === "turnEnded") {
    try {
      fs.writeFileSync(file, reply);
      if (canResumeSession) fs.writeFileSync(sessionFile(file), message.sessionId);
    } catch {}
  }
}

function startupConfig() {
  const config = new Map<string, string>();
  for (const name of ["model", "effort", "mode"] as const) {
    const value = flags[name];
    if (value !== undefined) config.set(name, value);
  }
  return config;
}

function resumeTarget(): ResumeTarget | null {
  if (flags.resume !== undefined) return { kind: "session", sessionId: flags.resume };
  return flags.continue ? { kind: "latest" } : null;
}

function writeToTerminal(sequence: string) {
  try {
    fs.writeSync(process.stdout.fd, sequence);
  } catch {}
}

const status = createStatusReporter(writeToTerminal);
const resume = createResumeReporter({
  write: writeToTerminal,
  token: process.env.CLAUDESAURUS_REPLAY ? null : resumeToken,
  pid: ownerPid(),
  command: resumeCommand(),
  cwd,
});
process.on("SIGCONT", () => resume.rereport());
const sessionStore = createSessionStore();

const { root, view } = openPage({
  name: "Claudesaurus",
  html: path.join("ui", "index.html"),
  onQuit: () => quit(),
  onResize(size) {
    debug?.note("resize", size);
  },
  onFocus(focused) {
    debug?.note("focus", focused);
    status.focus(focused);
    autoClose?.focus(focused);
  },
});

const debugDirectory = process.env.CLAUDESAURUS_DEBUG_DIR;
const debug = debugDirectory ? startDebugCapture(debugDirectory, view.webContents) : null;
if (debugDirectory) {
  root.setLogFile(path.join(debugDirectory, "engine.log"));
  setInterval(() => debug?.note("stats", { at: Date.now(), ...root.surfaceStats() }), 1000);
  let profiling = false;
  process.on("SIGUSR2", async () => {
    profiling = !profiling;
    if (profiling) root.startProfile();
    else debug?.note("profile", await root.stopProfile());
  });
}

const settings = loadSettings();

function applyDrawing() {
  root.setRender({
    tiles: settings.drawing === "patches" ? "off" : "auto",
    ...JSON.parse(process.env.CLAUDESAURUS_RENDER ?? "{}"),
  });
}
applyDrawing();

let history: MainMessage[] = [];
let pageReady = false;

let sessionId: string | null = null;
let canResumeSession = false;
let hasConversation = false;
let pendingResumeId: string | null = flags.resume ?? null;
let readyUpdate: ReadyUpdate | null = null;

function readAppVersion() {
  if (process.env.CLAUDESAURUS_VERSION) return process.env.CLAUDESAURUS_VERSION;
  try {
    const pkg = z
      .object({ version: z.string() })
      .safeParse(JSON.parse(fs.readFileSync(path.join(__dirname, "..", "package.json"), "utf8")));
    return pkg.success ? pkg.data.version : "";
  } catch {
    return "";
  }
}

const PROMPT_TITLE_LENGTH = 80;

function promptTitle(text: string) {
  const line = text.replace(/\s+/g, " ").trim();
  return line.length > PROMPT_TITLE_LENGTH ? `${line.slice(0, PROMPT_TITLE_LENGTH - 1)}…` : line;
}

function describeSessions(sessions: PastSession[]): PastSession[] {
  const described = sessions.map((past) => {
    const stored = sessionStore.get(past.sessionId);
    return {
      ...past,
      title: stored?.title || past.title,
      updatedAt: past.updatedAt ?? (stored ? new Date(stored.updatedAt).toISOString() : null),
    };
  });
  const time = (past: PastSession) => Date.parse(past.updatedAt ?? "") || 0;
  return described.toSorted((a, b) => time(b) - time(a));
}

function rememberSession(text: string | null) {
  if (!sessionId) return;
  sessionStore.update(sessionId, { agent: currentAgentId });
  if (text && !sessionStore.get(sessionId)?.title) {
    sessionStore.update(sessionId, { title: promptTitle(text) });
    subagents.retitle();
  }
}

function reportResume() {
  const activeSession = (canResumeSession && hasConversation ? sessionId : null) ?? pendingResumeId;
  const state: ResumeState = {
    version: 1,
    kind: "chat",
    agentId: currentAgentId,
    sessionId: activeSession,
  };
  if (activeSession === null && currentAgentId === firstAgentId) {
    if (flags.model) state.model = flags.model;
    if (flags.effort) state.effort = flags.effort;
    if (flags.mode) state.mode = flags.mode;
  }
  resume.update(state);
}

function emit(original: MainMessage) {
  const message: MainMessage =
    original.type === "sessions"
      ? { ...original, sessions: describeSessions(original.sessions) }
      : original;
  debug?.record(message);
  recordReply(message);
  status.observe(message);
  if (message.type === "connecting") {
    history = [];
    currentAgentId = message.agent.id;
    sessionId = null;
    canResumeSession = false;
    hasConversation = false;
    reportResume();
  }
  if (message.type === "session") {
    pendingResumeId = null;
    sessionId = message.session.sessionId;
    currentAgentId = message.session.agent.id;
    canResumeSession = message.session.features.resume;
    hasConversation = message.session.loadingHistory;
    history = history.filter((earlier) => earlier.type === "account");
    root.setTitle("Claudesaurus");
    if (hasConversation) rememberSession(null);
    reportResume();
  }
  if (message.type === "userMessage") {
    hasConversation = true;
    rememberSession(message.text);
    reportResume();
  }
  if (message.type === "update") {
    if (
      !hasConversation &&
      (message.update.sessionUpdate === "user_message_chunk" ||
        message.update.sessionUpdate === "agent_message_chunk")
    ) {
      hasConversation = true;
      reportResume();
    }
    if (message.update.sessionUpdate === "session_info_update" && message.update.title) {
      root.setTitle(`Claudesaurus · ${message.update.title}`);
      if (sessionId) sessionStore.update(sessionId, { title: message.update.title });
      subagents.retitle();
    }
    if (message.update.sessionUpdate === "usage_update" && sessionId) {
      sessionStore.update(sessionId, { used: message.update.used, size: message.update.size });
    }
  }
  const transient = [
    "sessions",
    "agents",
    "celebrate",
    "subagents",
    "background",
    "backgroundTask",
    "backgroundTaskEnded",
    "selfTurnEnded",
  ];
  if (!transient.includes(message.type)) {
    history.push(message);
  }
  background.observe(message);
  if (pageReady) view.webContents.send(MAIN_CHANNEL, message);
  if (message.type === "session") {
    canSteer = message.session.features.steer;
    turnRunning = false;
    updates = [];
    subagents.restore(loadSubagents(message.session.sessionId));
  }
  if (message.type === "session") rememberModel(message.session.configOptions);
  if (message.type === "configOptions") rememberModel(message.configOptions);
  if (message.type === "update" && message.update.sessionUpdate === "config_option_update") {
    rememberModel(message.update.configOptions);
  }
  if (message.type === "update" && message.update.sessionUpdate === "current_mode_update") {
    currentMode = message.update.currentModeId;
  }
  if (message.type === "turnStarted") {
    turnRunning = true;
    autoClose?.turnStarted();
    subagents.turnStarted();
  }
  if (message.type === "turnEnded") {
    turnRunning = false;
    if (message.stopReason !== "cancelled") deliverUpdates();
    if (!turnRunning) autoClose?.turnEnded(message.stopReason);
  }
  if (message.type === "historyLoaded") {
    autoClose?.historyLoaded();
    restoreUsage();
  }
}

function restoreUsage() {
  const stored = sessionId ? sessionStore.get(sessionId) : null;
  if (stored?.used === undefined || stored.size === undefined) return;
  emit({
    type: "update",
    update: { sessionUpdate: "usage_update", used: stored.used, size: stored.size },
  });
}

const adapterPackage = require.resolve("@agentclientprotocol/claude-agent-acp/package.json");
const claude = {
  nodePath: process.env.CLAUDESAURUS_NODE ?? "node",
  adapterEntry: path.join(path.dirname(adapterPackage), "dist", "index.js"),
};

function claudesaurusServer(): McpServer {
  return {
    name: "claudesaurus",
    command: claude.nodePath,
    args: [path.join(__dirname, "mcp.cjs")],
    env: [
      { name: "CLAUDESAURUS_CHAT_SOCKET", value: chatSocket.path() },
      { name: "CLAUDESAURUS_SUBAGENT", value: flags["parent-block"] ? "1" : "0" },
    ],
  };
}

const firstAgentId = resolveAgentId(
  flags.agent ??
    (flags.resume === undefined ? undefined : sessionStore.get(flags.resume)?.agent) ??
    settings.agent,
);
let currentAgentId = firstAgentId;

function startAgent(
  agentId: string,
  resume: ResumeTarget | null,
  config = new Map<string, string>(),
  prompt: string | null = null,
): Agent {
  const started = createAgent({
    cwd,
    env: agentEnv(),
    agent: { id: agentId, name: agentName(agentId, null) },
    prepare: (report) => prepareLaunch(agentId, claude, report),
    startupConfig: config,
    defaultMode: settings.mode,
    resume,
    systemPromptAppend: flags["result-file"]
      ? `${SYSTEM_PROMPT_APPEND}\n\n${SUBAGENT_PROMPT_APPEND}`
      : SYSTEM_PROMPT_APPEND,
    mcpServers: [claudesaurusServer()],
    firstPrompt: prompt,
    modeCeiling: flags["mode-ceiling"] ?? null,
    openTerminal: (command, label) => openRexPane(command, cwd, label),
    openInBrowser: (url) => void openInBrowser(url),
    emit,
  });
  void started.start();
  return started;
}

let agent: Agent = process.env.CLAUDESAURUS_REPLAY
  ? createReplayAgent(process.env.CLAUDESAURUS_REPLAY, emit)
  : startAgent(firstAgentId, resumeTarget(), startupConfig(), firstPrompt);
if (process.env.CLAUDESAURUS_REPLAY) void agent.start();

function switchAgent(nextId: string) {
  agent.dispose();
  pendingResumeId = null;
  currentAgentId = nextId;
  settings.agent = nextId;
  saveSettings(settings);
  agent = startAgent(nextId, null);
}

async function listAgents() {
  const version = JSON.parse(fs.readFileSync(adapterPackage, "utf8")).version ?? "";
  emit({ type: "agents", agents: await agentChoices(String(version)) });
}

const updateUrl = process.env.CLAUDESAURUS_UPDATE_URL;
const autoUpdateEnabled =
  (process.env.CLAUDESAURUS_PACKAGED === "1" || Boolean(updateUrl)) &&
  !process.env.CLAUDESAURUS_REPLAY &&
  process.env.CLAUDESAURUS_NO_AUTO_UPDATE !== "1";

const updater = autoUpdateEnabled
  ? startAutoUpdater({
      currentVersion: readAppVersion(),
      nodePath: claude.nodePath,
      releaseUrl: updateUrl,
      initialDelayMs: updateUrl ? 500 : undefined,
      pollIntervalMs: updateUrl ? 2000 : undefined,
      checkIntervalMs: updateUrl ? 0 : undefined,
      onUpdateReady(update) {
        readyUpdate = update;
        debug?.note("updateReady", update);
        if (pageReady) {
          view.webContents.send(MAIN_CHANNEL, {
            type: "updateReady",
            version: update.version,
          } satisfies MainMessage);
        }
      },
    })
  : null;

function quit(clearResume = true) {
  updater?.stop();
  debug?.stop();
  if (rexBlock) unpublishSocket(rexBlock, chatSocket.path());
  chatSocket.close();
  subagents.dispose();
  sessionStore.flush();
  status.clear();
  if (clearResume) resume.clear();
  agent.dispose();
  root.stop();
}

function restart() {
  const restartFile = process.env.CLAUDESAURUS_RESTART_FILE;
  if (!restartFile) {
    emit({
      type: "error",
      fatal: false,
      message: "Restart is only available when started with the claudesaurus command.",
    });
    return;
  }
  const payload = {
    sessionId: canResumeSession && hasConversation ? sessionId : null,
    agentId: currentAgentId,
    root: readyUpdate?.root ?? null,
    version: readyUpdate?.version ?? null,
  };
  fs.writeFileSync(restartFile, JSON.stringify(payload));
  quit(false);
}

function toast(text: string) {
  view.webContents.send(MAIN_CHANNEL, { type: "toast", text } satisfies MainMessage);
}

async function openLink(url: string) {
  if (rexBlock && GITHUB_PULL_REQUEST_URL.test(url)) {
    try {
      await openPullRequestPane(url, cwd, chatSocket.path());
      toast("Opened the pull request");
      return;
    } catch (error) {
      debug?.note("openPullRequestPane", String(error));
    }
  }
  root.setClipboard(url);
  toast("Link copied");
}

async function openInBrowser(url: string) {
  if (rexBlock) {
    try {
      await openInRexClient(url);
      return;
    } catch (error) {
      debug?.note("openInRexClient", String(error));
    }
  }
  root.setClipboard(url);
  toast("Link copied: open it in your browser");
}

view.webContents.ipc.on(UI_CHANNEL, (event, message: UiMessage) => {
  if (event.senderFrame !== view.webContents.mainFrame) return;
  switch (message.type) {
    case "ready":
      pageReady = true;
      view.webContents.send(MAIN_CHANNEL, { type: "zen", zen: settings.zen } satisfies MainMessage);
      if (readyUpdate) {
        view.webContents.send(MAIN_CHANNEL, {
          type: "updateReady",
          version: readyUpdate.version,
        } satisfies MainMessage);
      }
      if (draft !== null) {
        view.webContents.send(MAIN_CHANNEL, { type: "draft", text: draft } satisfies MainMessage);
        draft = null;
      }
      for (const earlier of history) view.webContents.send(MAIN_CHANNEL, earlier);
      view.webContents.send(MAIN_CHANNEL, {
        type: "subagents",
        subagents: subagentList.map(info),
      } satisfies MainMessage);
      view.webContents.send(MAIN_CHANNEL, {
        type: "background",
        commands: background.list().map(backgroundInfo),
      } satisfies MainMessage);
      break;
    case "prompt":
      autoClose?.userWrote();
      emit({ type: "userMessage", text: message.text, images: message.images });
      background.promptStarting();
      void agent.prompt(message.text, message.images);
      break;
    case "steer":
      autoClose?.userWrote();
      emit({ type: "userMessage", text: message.text, images: message.images });
      if (background.inSelfTurn()) {
        background.promptStarting();
        void agent.prompt(message.text, message.images);
      } else void agent.steer(message.text, message.images);
      break;
    case "cancel":
      subagents.stopThisTurn();
      background.cancel();
      void agent.cancel();
      break;
    case "permission":
      agent.resolvePermission(message.requestId, message.optionId);
      break;
    case "answer":
      agent.answerQuestion(message.requestId, message.answer);
      break;
    case "setConfig":
      void agent.setConfig(message.configId, message.value);
      break;
    case "newSession":
      void agent.newSession();
      break;
    case "listSessions":
      void agent.listSessions();
      break;
    case "resume":
      void agent.resume(message.sessionId);
      break;
    case "listAgents":
      void listAgents();
      break;
    case "switchAgent":
      switchAgent(message.agentId);
      break;
    case "authenticate":
      void agent.authenticate(message.methodId);
      break;
    case "retryAuth":
      void agent.retryAuth();
      break;
    case "setDrawing":
      settings.drawing = message.drawing;
      saveSettings(settings);
      applyDrawing();
      break;
    case "setZen":
      settings.zen = message.zen;
      saveSettings(settings);
      break;
    case "copy":
      root.setClipboard(message.text);
      break;
    case "openLink":
      void openLink(message.url);
      break;
    case "focusSubagent":
      subagents.focus(message.id);
      break;
    case "looked":
      autoClose?.looked();
      break;
    case "restart":
      restart();
      break;
    case "quit":
      quit();
      break;
  }
});

view.webContents.on("did-start-navigation", (details) => {
  if (details.isMainFrame && !details.isSameDocument) pageReady = false;
});

view.webContents.on("did-finish-load", () => {
  debug?.note("info", { ...root.info, displayScale: root.displayScale });
});
