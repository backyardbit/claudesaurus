import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { parseArgs } from "node:util";
import type { SessionConfigOption } from "@agentclientprotocol/sdk";
import { z } from "zod";
import {
  type Draft,
  MAIN_CHANNEL,
  type MainMessage,
  type ModelChoice,
  type PastSession,
  UI_CHANNEL,
  type UiMessage,
} from "../shared/protocol";
import type { RequestRange } from "../shared/spending";
import { isLive, parentMessage } from "../shared/subagents";
import { type Agent, createAgent, type ResumeTarget, verifyLaunch } from "./agent";
import { createAutoClose, createThreadClose } from "./autoClose";
import { backgroundInfo, createBackgroundWork } from "./background";
import { createBash } from "./bash";
import { selectChoices } from "./capabilities";
import {
  type ChatMessage,
  createChatSocket,
  expandHome,
  publishSocket,
  sendToChat,
  socketOf,
  unpublishSocket,
} from "./chatSocket";
import { createConnectors } from "./connectors";
import { startDebugCapture } from "./debug";
import {
  conversationOf,
  type Fork,
  loadFork,
  saveFork,
  takeForkFile,
  writeForkFile,
} from "./forks";
import { createHostPreparer } from "./hosts";
import { agentChoices, openRexPane, prepareLaunch, type Release } from "./launch";
import { flushLimitsCache, limits, limitsFast, warmLimitsCache } from "./limits";
import { discoverModels, favorite, readFavorites } from "./modelPicker";
import { approvesEverything, modeOption, modeRank } from "./modes";
import { openPage } from "./page";
import { attachPrIpc } from "./prIpc";
import { createProjectsClient } from "./projects/api";
import { claudeIconFontUrl } from "./projects/iconFont";
import { readClaudeSignIn } from "./projects/signIn";
import { agentName, CLAUDE_ID, resolveAgentId } from "./registry";
import { createReplayAgent } from "./replay";
import {
  createResumeReporter,
  OSC7577_TOKEN_ENV,
  ownerPid,
  type ResumeState,
  resumeCommand,
  takeResumeToken,
} from "./resume";
import {
  openForkPane,
  openInRexClient,
  openProjectsPane,
  renameChatTab,
  rexBlock,
  takeDraftFile,
} from "./rexPanes";
import { createSessionStore } from "./sessionStore";
import { loadSettings, saveSettings } from "./settings";
import {
  flushSpendingCache,
  spending,
  spendingFast,
  summarize,
  warmSpendingCache,
} from "./spending";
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
import { THEME_ENV } from "./theme";
import { createThreadNamer, lunaTitle } from "./threadTitle";
import { type ReadyUpdate, startAutoUpdater } from "./updater";
import { clip, ErrorMessageSchema, writeToTerminal } from "./util";
import { createWorkflowRuns } from "./workflowRuns";

const resumeToken = takeResumeToken();
const restartFile = process.env.CLAUDESAURUS_RESTART_FILE;
delete process.env.CLAUDESAURUS_RESTART_FILE;
const RUNTIME_ENV_PREFIXES = ["ELECTRON_", "PIXEL_", "CHROME_"];

warmSpendingCache();
warmLimitsCache();

let pendingRange: RequestRange | undefined;
let scanning = false;
async function requestSpending(range: RequestRange) {
  if (!range.force) {
    const fast = await spendingFast(range, cwd).catch(() => null);
    if (fast) {
      emit({ type: "spending", report: fast });
      if (!fast.refreshing) return;
    }
  }
  pendingRange = range;
  if (scanning) return;
  scanning = true;
  try {
    while (pendingRange) {
      const request = pendingRange;
      pendingRange = undefined;
      const report = await spending(request, cwd).catch(() =>
        summarize(request, new Date(), cwd, [], true),
      );
      emit({ type: "spending", report });
    }
  } finally {
    scanning = false;
  }
}
let loadingLimits = false;
let pendingLimitsForce: boolean | null = null;
async function requestLimits(force = false) {
  if (!force) {
    const fast = await limitsFast().catch(() => null);
    if (fast) {
      emit({ type: "limits", report: fast });
      if (!fast.refreshing) return;
    }
  }
  pendingLimitsForce = pendingLimitsForce === true || force;
  if (loadingLimits) return;
  loadingLimits = true;
  try {
    while (pendingLimitsForce !== null) {
      const nextForce = pendingLimitsForce;
      pendingLimitsForce = null;
      const report = await limits(nextForce).catch(() => ({
        checkedAt: new Date().toISOString(),
        refreshing: false,
        providers: [],
      }));
      emit({ type: "limits", report });
    }
  } finally {
    loadingLimits = false;
  }
}
const TRANSIENT = new Set([
  "spending",
  "limits",
  "sessions",
  "agents",
  "projects",
  "celebrate",
  "subagents",
  "background",
  "backgroundTask",
  "backgroundTaskEnded",
  "selfTurnEnded",
]);

const optionalString = z.string().optional().catch(undefined);
const STRING_FLAGS = [
  "model",
  "effort",
  "mode",
  "resume",
  "agent",
  "draft-file",
  "prompt-file",
  "fork-file",
  "result-file",
  "parent-block",
  "parent-socket",
  "chat-socket",
  "folder",
  "mode-ceiling",
] as const;

const FlagsSchema = z.object({
  model: optionalString,
  effort: optionalString,
  mode: optionalString,
  resume: optionalString,
  continue: z.boolean().optional().catch(undefined),
  agent: optionalString,
  "draft-file": optionalString,
  "prompt-file": optionalString,
  "fork-file": optionalString,
  "result-file": optionalString,
  "parent-block": optionalString,
  "parent-socket": optionalString,
  "chat-socket": optionalString,
  folder: optionalString,
  "mode-ceiling": z.coerce.number().int().optional().catch(undefined),
});

const flags = FlagsSchema.parse(
  parseArgs({
    args: process.argv.slice(2),
    options: {
      continue: { type: "boolean" },
      ...Object.fromEntries(STRING_FLAGS.map((name) => [name, { type: "string" as const }])),
    },
    strict: false,
  }).values,
);

const parentSocket = flags["parent-socket"] ? expandHome(flags["parent-socket"]) : null;
const isSubagent = flags["result-file"] !== undefined || parentSocket !== null;
const folder = flags.folder === undefined ? null : path.resolve(os.homedir(), flags.folder);
const folderMissing =
  folder !== null && !fs.statSync(folder, { throwIfNoEntry: false })?.isDirectory();
if (folder && !folderMissing) process.chdir(folder);
const cwd = process.cwd();
const bash = createBash(cwd, agentEnv(), emit);

let draft = takeDraftFile(flags["draft-file"]);
const firstPrompt = takeDraftFile(flags["prompt-file"]);
const forked = takeForkFile(flags["fork-file"]);

const chatSocket = createChatSocket(
  (message) => {
    switch (message.type) {
      case "celebrate":
        threadClose?.merged();
        emit(message);
        return undefined;
      case "spawnSubagent":
        return subagents.spawn(message);
      case "listSubagents":
        return subagents.describe();
      case "waitForBackground":
        return background.waitFor(message.ids, message.waiting);
      case "cancelSubagent":
        return subagents.cancel(message.id);
      case "askParent":
        return askParent(message.question);
      case "subagentQuestion":
        return subagents.receiveQuestion(message.from, message.question);
      case "subagentReply":
        subagents.receiveReply(message.from, message.reply, message.sessionId);
        return undefined;
      case "subagentFailed":
        subagents.receiveFailure(message.from, message.reason);
        return undefined;
      case "messageSubagent":
        return subagents.message(message.id, message.text);
      case "parentMessage":
        autoClose?.answered();
        queueUpdate(parentMessage(message.text));
        return "Delivered.";
      case "draft":
        if (pageReady) send(message);
        else draft = message.text;
        return undefined;
    }
  },
  flags["chat-socket"] ? expandHome(flags["chat-socket"]) : null,
);

const tellParent = (message: ChatMessage) =>
  parentSocket ? sendToChat(parentSocket, message) : Promise.resolve(null);

async function askParent(question: string) {
  const parent = flags["parent-block"];
  if (!parent || !rexBlock) throw new Error("You were not started as a subagent.");
  const socket = parentSocket ?? socketOf(parent);
  if (!socket) throw new Error("The agent that started you is not running any more.");
  const answer = await sendToChat(socket, { type: "subagentQuestion", from: rexBlock, question });
  autoClose?.asked();
  return answer ?? "Your question went to the agent that started you.";
}

if (rexBlock) publishSocket(rexBlock, chatSocket.path());

if (folderMissing && rexBlock) {
  const reason = `${folder} does not exist on ${os.hostname()}`;
  writeToTerminal(`${reason}.\r\n`);
  void tellParent({ type: "subagentFailed", from: rexBlock, reason })
    .catch(() => {})
    .finally(() => process.exit(1));
}

let subagentList: Subagent[] = [];
let currentModel: string | null = null;
let currentEffort: string | null = null;
let currentMode: string | null = null;
let updates: string[] = [];
let turnRunning = false;
let canSteer = false;
let reply = "";
let replyEnded = false;
let history: MainMessage[] = [];
let pageReady = false;
let queuedDrafts: Draft[] = [];
let editing: Draft = { text: "", images: [] };
let sessionId: string | null = null;
let canResumeSession = false;
let hasConversation = false;
let pendingResumeId: string | null = flags.resume ?? null;
let readyUpdate: ReadyUpdate | null = null;

const canDeliver = () => !turnRunning || (canSteer && !background.inSelfTurn());

function queueUpdate(text: string) {
  updates.push(text);
  if (canDeliver()) deliverUpdates();
}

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

const workflowRuns = createWorkflowRuns((message) => emit(message));

const background = createBackgroundWork({
  emit: (message) => emit(message),
  wake: queueUpdate,
  holdChanged() {
    status.hold(background.held());
    autoClose?.consider();
  },
});

const autoClose = isSubagent
  ? createAutoClose({
      busy: () =>
        !canResumeSession ||
        updates.length > 0 ||
        subagentList.some(isLive) ||
        background.held() !== null,
      close: () => quit(),
    })
  : null;

const threadClose =
  rexBlock && !isSubagent
    ? createThreadClose({
        busy: () =>
          !pageReady ||
          !sessionId ||
          (hasConversation && !canResumeSession) ||
          !!hasActiveWork() ||
          bash.running() ||
          draft !== null ||
          queuedDrafts.length > 0 ||
          editing.text.length > 0 ||
          editing.images.length > 0,
        close: () => quit(),
      })
    : null;

const subagents = createSubagents({
  cwd,
  defaultAgent: () => currentAgentId,
  currentModel: () => currentModel,
  modeCeiling: () => (currentMode === null ? null : modeRank(currentMode)),
  chatTitle: () => (sessionId ? (sessionStore.get(sessionId)?.title ?? null) : null),
  chatSocket: () => chatSocket.path(),
  hosts: createHostPreparer({
    ownVersion: readAppVersion(),
    checkScript: path.join(__dirname, "host-check.cjs"),
  }),
  theme: () => page.theme(),
  onChange(list) {
    subagentList = list;
    if (sessionId) saveSubagents(sessionId, list);
    emit({ type: "subagents", subagents: list.map(info) });
    autoClose?.consider();
  },
  onFinished: queueUpdate,
});

let modelConfig: SessionConfigOption | undefined;
function rememberModel(options: SessionConfigOption[]) {
  const effort = options.find((o) => o.category === "thought_level");
  if (effort?.type === "select") currentEffort = effort.currentValue;
  const model = options.find((o) => o.id === "model" || o.category === "model");
  modelConfig = model;
  if (model?.type === "select") currentModel = model.currentValue;
  currentMode = modeOption(options)?.currentValue ?? currentMode;
}

function recordReply(message: MainMessage) {
  if (!isSubagent) return;
  const file = flags["result-file"];
  if (message.type === "turnStarted") {
    reply = "";
    replyEnded = false;
  } else if (message.type === "update" && message.update.sessionUpdate === "tool_call") {
    replyEnded = true;
  } else if (
    message.type === "update" &&
    message.update.sessionUpdate === "agent_message_chunk" &&
    message.update.content.type === "text"
  ) {
    if (replyEnded && message.update.content.text.trim()) {
      reply = "";
      replyEnded = false;
    }
    reply += message.update.content.text;
  } else if (message.type === "turnEnded") {
    const sessionId = canResumeSession ? message.sessionId : null;
    if (rexBlock) {
      void tellParent({ type: "subagentReply", from: rexBlock, reply, sessionId }).catch(() => {});
    }
    if (!file) return;
    try {
      fs.writeFileSync(file, reply);
      if (sessionId) fs.writeFileSync(sessionFile(file), sessionId);
    } catch {}
  }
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

const socket = process.env.PIXEL_CHAT_STREAM;
delete process.env.PIXEL_CHAT_STREAM;
const stream =
  socket && rexBlock && !process.env.PIXEL_PANE
    ? { socket, cols: process.stdout.columns, rows: process.stdout.rows }
    : undefined;
const cursor = stream && net.createConnection(`${stream.socket}.caret`);
cursor?.on("error", () => cursor.destroy());
const page = openPage({
  stream,
  name: "Claudesaurus",
  html: path.join("ui", "index.html"),
  onQuit: () => quit(),
  onResize: (size) => debug?.note("resize", size),
  onTheme: (theme) => subagents.retheme(theme),
  onFocus(focused) {
    debug?.note("focus", focused);
    status.focus(focused);
    autoClose?.focus(focused);
    threadClose?.focus(focused);
  },
});
const { root, view } = page;

const send = (message: MainMessage) => view.webContents.send(MAIN_CHANNEL, message);

const debugDirectory = process.env.CLAUDESAURUS_DEBUG_DIR;
const debug = debugDirectory
  ? startDebugCapture(debugDirectory, view.webContents, root, true)
  : null;

const settings = loadSettings();
const applyDrawing = () =>
  root.setRender({
    tiles: settings.drawing === "patches" ? "off" : "auto",
    ...JSON.parse(process.env.CLAUDESAURUS_RENDER ?? "{}"),
  });
applyDrawing();

function readAppVersion() {
  if (process.env.CLAUDESAURUS_VERSION) return process.env.CLAUDESAURUS_VERSION;
  try {
    return (
      z
        .object({ version: z.string() })
        .safeParse(JSON.parse(fs.readFileSync(path.join(__dirname, "..", "package.json"), "utf8")))
        .data?.version ?? ""
    );
  } catch {
    return "";
  }
}

function describeSessions(sessions: PastSession[]): PastSession[] {
  const time = (past: PastSession) => Date.parse(past.updatedAt ?? "") || 0;
  return sessions
    .map((past) => {
      const stored = sessionStore.get(past.sessionId);
      return {
        ...past,
        title: stored?.title || past.title,
        updatedAt: past.updatedAt ?? (stored ? new Date(stored.updatedAt).toISOString() : null),
      };
    })
    .toSorted((a, b) => time(b) - time(a));
}

function showThreadTitle(id: string, title: string) {
  root.setTitle(`Claudesaurus · ${title}`);
  status.observe({ type: "update", update: { sessionUpdate: "session_info_update", title } });
  if (rexBlock && !isSubagent && !process.env.CLAUDESAURUS_REPLAY) {
    void renameChatTab(rexBlock, title, () => sessionId === id).catch(() => {});
  }
}

const threadNamer = createThreadNamer(
  (text) => lunaTitle(text, agentEnv()),
  (id, title) => {
    sessionStore.update(id, { title, lunaNamed: true });
    if (id !== sessionId) return;
    showThreadTitle(id, title);
    subagents.retitle();
  },
);

function rememberSession(text: string | null) {
  if (!sessionId) return;
  sessionStore.update(sessionId, { agent: currentAgentId });
  if (text && !sessionStore.get(sessionId)?.title) {
    sessionStore.update(sessionId, { title: clip(text.replace(/\s+/g, " ").trim(), 80) });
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

function recordHistory(message: MainMessage) {
  if (message.type === "update") {
    const last = history.at(-1);
    const next = message.update;
    if (
      last?.type === "update" &&
      last.update._meta === undefined &&
      next._meta === undefined &&
      ((last.update.sessionUpdate === "agent_message_chunk" &&
        next.sessionUpdate === "agent_message_chunk" &&
        last.update.messageId === next.messageId &&
        last.update.content.type === "text" &&
        next.content.type === "text") ||
        (last.update.sessionUpdate === "agent_thought_chunk" &&
          next.sessionUpdate === "agent_thought_chunk" &&
          last.update.content.type === "text" &&
          next.content.type === "text"))
    ) {
      history[history.length - 1] = {
        type: "update",
        update: {
          ...last.update,
          content: { type: "text", text: last.update.content.text + next.content.text },
        },
      };
      return;
    }
  }
  history.push(message);
}

function emitInherited(id: string) {
  const inherited = loadFork(id);
  if (inherited) emit({ type: "inherited", ...inherited });
}

function emit(original: MainMessage) {
  const message: MainMessage =
    original.type === "sessions"
      ? { ...original, sessions: describeSessions(original.sessions) }
      : original;
  if (message.type === "session" || message.type === "connecting") bash.reset();
  debug?.record(message);
  recordReply(message);
  if (
    message.type === "update" &&
    message.update.sessionUpdate === "session_info_update" &&
    message.update.title &&
    sessionId &&
    sessionStore.get(sessionId)?.lunaNamed
  )
    return;
  status.observe(message);

  if (message.type === "connecting") {
    modelConfig = undefined;
    currentModel = null;
    currentMode = null;
    currentEffort = null;
    history = [];
    currentAgentId = message.agent.id;
    sessionId = null;
    canResumeSession = false;
    hasConversation = false;
    reportResume();
  } else if (message.type === "session") {
    pendingResumeId = null;
    sessionId = message.session.sessionId;
    currentAgentId = message.session.agent.id;
    canResumeSession = message.session.features.resume;
    hasConversation = message.session.loadingHistory;
    history = history.filter(
      (earlier) => earlier.type === "account" || earlier.type === "signedOut",
    );
    const stored = sessionStore.get(sessionId);
    threadNamer.start(
      hasConversation || isSubagent || process.env.CLAUDESAURUS_REPLAY || stored?.lunaNamed
        ? null
        : sessionId,
    );
    if (stored?.lunaNamed && stored.title) showThreadTitle(sessionId, stored.title);
    else root.setTitle("Claudesaurus");
    if (hasConversation) rememberSession(null);
    reportResume();
  } else if (message.type === "userMessage") {
    hasConversation = true;
    rememberSession(message.text);
    void threadNamer.prompt(message.text);
    reportResume();
  } else if (message.type === "update") {
    const { update } = message;
    if (
      !hasConversation &&
      (update.sessionUpdate === "user_message_chunk" ||
        update.sessionUpdate === "agent_message_chunk")
    ) {
      hasConversation = true;
      reportResume();
    }
    if (update.sessionUpdate === "session_info_update" && update.title) {
      root.setTitle(`Claudesaurus · ${update.title}`);
      if (sessionId) sessionStore.update(sessionId, { title: update.title });
      subagents.retitle();
    }
    if (update.sessionUpdate === "usage_update" && sessionId) {
      sessionStore.update(sessionId, { used: update.used, size: update.size });
    }
  }

  if (!TRANSIENT.has(message.type)) recordHistory(message);
  background.observe(message);
  workflowRuns.observe(message);
  if (pageReady) send(message);

  switch (message.type) {
    case "bash":
    case "background":
    case "subagents":
      threadClose?.activity();
      break;
    case "connecting":
      threadClose?.reset();
      break;
    case "session":
      threadClose?.reset();
      canSteer = message.session.features.steer;
      turnRunning = false;
      updates = [];
      subagents.restore(loadSubagents(message.session.sessionId));
      rememberModel(message.session.configOptions);
      emitInherited(message.session.sessionId);
      break;
    case "configOptions":
      rememberModel(message.configOptions);
      break;
    case "update":
      if (message.update.sessionUpdate === "config_option_update") {
        rememberModel(message.update.configOptions);
      } else if (message.update.sessionUpdate === "current_mode_update") {
        currentMode = message.update.currentModeId;
      }
      break;
    case "turnStarted":
      threadClose?.activity();
      turnRunning = true;
      autoClose?.turnStarted();
      subagents.turnStarted();
      break;
    case "turnEnded":
      threadClose?.turnEnded(message.stopReason);
      turnRunning = false;
      if (message.stopReason !== "cancelled") deliverUpdates();
      if (!turnRunning) autoClose?.turnEnded(message.stopReason);
      break;
    case "historyLoaded": {
      autoClose?.historyLoaded();
      const stored = sessionId ? sessionStore.get(sessionId) : null;
      if (stored?.used !== undefined && stored.size !== undefined) {
        emit({
          type: "update",
          update: { sessionUpdate: "usage_update", used: stored.used, size: stored.size },
        });
      }
      break;
    }
    default:
      break;
  }
}

const adapterPackage = require.resolve("@agentclientprotocol/claude-agent-acp/package.json");
const claude = {
  version: String(JSON.parse(fs.readFileSync(adapterPackage, "utf8")).version),
  nodePath: process.env.CLAUDESAURUS_NODE ?? "node",
  adapterEntry: path.join(path.dirname(adapterPackage), "dist", "index.js"),
};

const firstAgentId = resolveAgentId(
  flags.agent ??
    (flags.resume === undefined ? undefined : sessionStore.get(flags.resume)?.agent) ??
    settings.agent,
);
let currentAgentId = firstAgentId;

function agentEnv() {
  const env: NodeJS.ProcessEnv = {};
  for (const [key, value] of Object.entries(process.env)) {
    if (
      key !== OSC7577_TOKEN_ENV &&
      key !== THEME_ENV &&
      !RUNTIME_ENV_PREFIXES.some((p) => key.startsWith(p))
    ) {
      env[key] = value;
    }
  }
  return env;
}

const connectors = createConnectors({
  bundledVersion: claude.version,
  notify(state) {
    if (pageReady) send({ type: "connectors", state });
  },
  async verify(release) {
    const { launch } = await prepareLaunch(release, claude, () => {});
    await verifyLaunch(launch, agentEnv());
  },
});

const catalog = discoverModels(
  async (id) => {
    const release = await connectors.resolve(id);
    const { launch } = await prepareLaunch(release, claude, () => {});
    return verifyLaunch(launch, agentEnv(), cwd);
  },
  (models, loading) => send({ type: "catalog", models, loading }),
);

function listModels() {
  send({ type: "favorites", keys: readFavorites() });
  if (hasConversation || process.env.CLAUDESAURUS_REPLAY) return;
  const installed = new Set([CLAUDE_ID, ...connectors.state().connectors.map((c) => c.id)]);
  installed.delete(currentAgentId);
  catalog.list([...installed].map((id) => ({ id, name: agentName(id, null) })));
}

function deliverPrompt(message: Draft, steer: boolean) {
  threadClose?.reset();
  autoClose?.userWrote();
  emit({ type: "userMessage", text: message.text, images: message.images });
  if (!steer || background.inSelfTurn()) {
    background.promptStarting();
    void agent.prompt(bash.withContext(message.text), message.images);
  } else {
    void agent.steer(bash.withContext(message.text), message.images);
  }
}
let routing = false;
async function sendSelected(model: ModelChoice, draft: Draft) {
  const id = model.agent.id;
  const failed = () => send({ type: "modelFailed", draft });
  if (routing || hasConversation || turnRunning) return failed();
  routing = true;
  try {
    const changing = id !== currentAgentId;
    if (changing) {
      if (!catalog.has(id, model.value)) return failed();
      agent.dispose();
      pendingResumeId = null;
      currentAgentId = id;
      agent = startAgent(id, null);
    }
    const target = agent;
    await startup;
    const option = modelConfig;
    if (
      target !== agent ||
      !sessionId ||
      hasConversation ||
      !option ||
      !selectChoices(option).some((c) => c.value === model.value)
    )
      return failed();
    if (option.currentValue !== model.value) {
      const updated = await target.setConfig(option.id, model.value);
      if (
        !updated?.some((o) => o.id === option.id && o.currentValue === model.value) ||
        target !== agent ||
        hasConversation
      )
        return failed();
    }
    if (changing) {
      settings.agent = id;
      try {
        saveSettings(settings);
      } catch {
        send({ type: "toast", text: "Could not save default agent" });
      }
    }
    deliverPrompt(draft, false);
  } finally {
    routing = false;
  }
}

let startup = Promise.resolve();
function startAgent(
  agentId: string,
  target: ResumeTarget | null,
  config = new Map<string, string>(),
  prompt: string | null = null,
  fork: Fork | null = null,
): Agent {
  let release: Release | undefined;
  let adopting = fork;
  const started = createAgent({
    cwd,
    env: agentEnv(),
    agent: { id: agentId, name: agentName(agentId, null) },
    async prepare(report) {
      release = await connectors.resolve(agentId);
      return prepareLaunch(release, claude, report);
    },
    startupConfig: config,
    defaultMode: settings.mode,
    resume: target,
    systemPromptAppend: isSubagent
      ? `${SYSTEM_PROMPT_APPEND}\n\n${SUBAGENT_PROMPT_APPEND}`
      : SYSTEM_PROMPT_APPEND,
    mcpServers: [
      {
        name: "claudesaurus",
        command: claude.nodePath,
        args: [path.join(__dirname, "mcp.cjs")],
        env: [
          { name: "CLAUDESAURUS_CHAT_SOCKET", value: chatSocket.path() },
          { name: "CLAUDESAURUS_SUBAGENT", value: flags["parent-block"] ? "1" : "0" },
        ],
      },
    ],
    firstPrompt: prompt,
    handoff: fork?.handoff ?? null,
    modeCeiling: flags["mode-ceiling"] ?? null,
    approvesEverything: () => approvesEverything(agentId, currentMode),
    openTerminal: (command, label) => openRexPane(command, cwd, label),
    openInBrowser: (url) => void openInBrowser(url),
    emit(message) {
      if (release && (message.type === "session" || message.type === "auth")) {
        void connectors.connected(release);
        release = undefined;
      }
      if (message.type === "session") {
        const { sessionId: id, loadingHistory } = message.session;
        if (adopting && !loadingHistory) {
          saveFork(id, adopting);
          if (adopting.title) sessionStore.update(id, { title: adopting.title });
        }
        adopting = null;
      }
      emit(message);
    },
  });
  startup = started.start();
  return started;
}

const startupConfig = new Map(
  (["model", "effort", "mode"] as const).flatMap((k) =>
    flags[k] !== undefined ? [[k, flags[k]]] : [],
  ),
);
const initialResume: ResumeTarget | null =
  flags.resume !== undefined
    ? { kind: "session", sessionId: flags.resume }
    : flags.continue
      ? { kind: "latest" }
      : null;

let agent: Agent = process.env.CLAUDESAURUS_REPLAY
  ? createReplayAgent(process.env.CLAUDESAURUS_REPLAY, emit)
  : startAgent(
      firstAgentId,
      initialResume,
      startupConfig,
      folderMissing ? null : firstPrompt,
      forked,
    );
if (process.env.CLAUDESAURUS_REPLAY) void agent.start();

const updateUrl = process.env.CLAUDESAURUS_UPDATE_URL;
const updater =
  (process.env.CLAUDESAURUS_PACKAGED === "1" || Boolean(updateUrl)) &&
  !process.env.CLAUDESAURUS_REPLAY &&
  process.env.CLAUDESAURUS_NO_AUTO_UPDATE !== "1"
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
          if (pageReady) send({ type: "updateReady", version: update.version });
        },
      })
    : null;

async function updateAll() {
  const previous = agent;
  const session = sessionId;
  const failures = await connectors.updateAll(updater?.checkNow);
  if (!failures) return;
  if (failures.length) {
    const names = failures.map((item) => item.name).join(", ");
    send({ type: "toast", text: `Could not update ${names}. Retry or see /fork for details.` });
    return;
  }
  if (!readyUpdate && !connectors.needsReconnect(currentAgentId)) {
    send({ type: "toast", text: "Connectors updated" });
    return;
  }
  if (previous !== agent || session !== sessionId || hasActiveWork() || bash.running()) {
    send({ type: "toast", text: "Updates ready. Apply when the chat is idle." });
    return;
  }
  if (hasConversation && !canResumeSession) {
    send({ type: "toast", text: "Updates ready for the next chat." });
    return;
  }
  if (readyUpdate) {
    if (editing.text || editing.images.length || queuedDrafts.length) {
      send({ type: "toast", text: "Send or clear drafts before restarting to apply updates." });
      return;
    }
    restart();
  } else reconnect(hasConversation ? session : null);
}

async function updateConnector(id: string) {
  const previous = agent;
  const session = sessionId;
  if (!(await connectors.update(id))) return;
  if (id !== currentAgentId || previous !== agent || session !== sessionId) {
    send({ type: "toast", text: `${agentName(id, null)} updated` });
    return;
  }
  if (hasActiveWork()) {
    send({ type: "toast", text: "Update installed. Reconnect when the chat is idle." });
    return;
  }
  if (hasConversation && !canResumeSession) {
    send({ type: "toast", text: "Update installed for the next chat." });
    return;
  }
  reconnect(hasConversation ? session : null);
}

function hasActiveWork() {
  return (
    turnRunning ||
    background.held() ||
    background.list().some((item) => item.endedAt === null) ||
    subagentList.some(isLive) ||
    updates.length > 0
  );
}

function reconnect(resumeId: string | null) {
  const config = new Map<string, string>();
  if (currentModel) config.set("model", currentModel);
  if (currentEffort) config.set("effort", currentEffort);
  if (currentMode) config.set("mode", currentMode);
  pendingResumeId = resumeId;
  agent.dispose();
  agent = startAgent(
    currentAgentId,
    pendingResumeId ? { kind: "session", sessionId: pendingResumeId } : null,
    config,
  );
}

async function forkTo(agentId: string, handoff: string) {
  const session = history.find((earlier) => earlier.type === "session")?.session;
  if (!session) return;
  const file = writeForkFile({
    from: session.agent,
    title: sessionStore.get(session.sessionId)?.title ?? null,
    handoff,
    messages: conversationOf(history),
  });
  const kept = { "--model": currentModel, "--effort": currentEffort, "--mode": currentMode };
  const config =
    agentId === session.agent.id
      ? Object.entries(kept).flatMap(([flag, value]) => (value ? [flag, value] : []))
      : [];
  try {
    await openForkPane(cwd, ["--agent", agentId, "--fork-file", file, ...config], page.theme());
  } catch (error) {
    fs.rmSync(path.dirname(file), { recursive: true, force: true });
    const reason = rexBlock ? ErrorMessageSchema.parse(error) : "A fork opens in a Rex pane.";
    send({ type: "toast", text: `Could not fork: ${reason}` });
  }
}

function quit(clearResume = true) {
  void flushSpendingCache();
  void flushLimitsCache();
  threadClose?.dispose();
  connectors.stop();
  updater?.stop();
  debug?.stop();
  if (rexBlock) unpublishSocket(rexBlock, chatSocket.path());
  chatSocket.close();
  bash.reset();
  subagents.dispose();
  sessionStore.flush();
  status.clear();
  if (clearResume) resume.clear();
  agent.dispose();
  root.stop();
}

function restart() {
  const state = connectors.state();
  if (state.updatingAll || state.connectors.some((item) => item.status === "installing")) {
    send({ type: "toast", text: "Wait for connector updates to finish." });
    return;
  }
  if (hasActiveWork()) {
    send({ type: "toast", text: "Wait for active work to finish before restarting." });
    return;
  }
  if (hasConversation && !canResumeSession) {
    send({ type: "toast", text: "This agent cannot resume the current chat." });
    return;
  }

  if (!restartFile) {
    emit({
      type: "error",
      fatal: false,
      message: "Restart is only available when started with the claudesaurus command.",
    });
    return;
  }
  fs.writeFileSync(
    restartFile,
    JSON.stringify({
      sessionId: canResumeSession && hasConversation ? sessionId : null,
      agentId: currentAgentId,
      root: readyUpdate?.root ?? null,
      version: readyUpdate?.version ?? null,
    }),
    { mode: 0o600 },
  );
  quit(false);
}

async function openExternal(
  url: string,
  tryRex: (() => Promise<void>) | null,
  note: string,
  fallbackToast: string,
  successToast?: string,
) {
  if (rexBlock && tryRex) {
    try {
      await tryRex();
      if (successToast) send({ type: "toast", text: successToast });
      return;
    } catch (error) {
      debug?.note(note, String(error));
    }
  }
  root.setClipboard(url);
  send({ type: "toast", text: fallbackToast });
}

const openInBrowser = (url: string) =>
  openExternal(
    url,
    async () => {
      await openInRexClient(url);
    },
    "openInRexClient",
    "Link copied: open it in your browser",
  );

view.webContents.ipc.on(UI_CHANNEL, (event, message: UiMessage) => {
  if (event.senderFrame !== view.webContents.mainFrame) return;
  switch (message.type) {
    case "backup":
      threadClose?.activity();
      queuedDrafts = message.queue;
      return;
    case "edit":
      threadClose?.activity();
      editing = { text: message.text, images: message.images ?? editing.images };
      return;
    case "caret":
      if (Number.isFinite(message.x) && Number.isFinite(message.y))
        cursor?.write(`${message.x} ${message.y}\n`);
      return;
    case "ready":
      threadClose?.activity();
      pageReady = true;
      send({ type: "favorites", keys: readFavorites() });
      send({ type: "connectors", state: connectors.state() });
      if (readyUpdate) send({ type: "updateReady", version: readyUpdate.version });
      if (draft !== null) {
        send({ type: "draft", text: draft });
        draft = null;
      }
      for (const earlier of history) send(earlier);
      if (editing.text || editing.images.length) queuedDrafts = [...queuedDrafts, editing];
      editing = { text: "", images: [] };
      if (queuedDrafts.length) send({ type: "restoreDrafts", queue: queuedDrafts });
      send({ type: "subagents", subagents: subagentList.map(info) });
      send({ type: "background", commands: background.list().map(backgroundInfo) });
      break;
    case "runBash":
      threadClose?.reset();
      if (sessionId) {
        autoClose?.userWrote();
        bash.run(message.command);
      }
      break;
    case "cancelBash":
      bash.cancel();
      break;
    case "prompt":
    case "steer":
      if (message.type === "prompt" && message.model) {
        void sendSelected(message.model, { text: message.text, images: message.images });
        break;
      }
      deliverPrompt(message, message.type === "steer");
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
      if (connectors.needsReconnect(currentAgentId)) reconnect(null);
      else void agent.newSession();
      break;
    case "listSessions":
      void agent.listSessions();
      break;
    case "resume":
      if (connectors.needsReconnect(currentAgentId)) reconnect(message.sessionId);
      else void agent.resume(message.sessionId);
      break;
    case "updateAll":
      void updateAll();
      break;
    case "checkConnectors":
      void connectors.check();
      break;
    case "updateConnector":
      void updateConnector(message.agentId);
      break;
    case "listAgents": {
      void agentChoices(claude.version).then((agents) => emit({ type: "agents", agents }));
      break;
    }
    case "loadSpending":
      void requestSpending(message.range);
      break;
    case "loadLimits":
      void requestLimits(Boolean(message.force));
      break;
    case "listProjects":
      if (currentAgentId !== CLAUDE_ID) break;
      void createProjectsClient({ signIn: readClaudeSignIn })
        .list({})
        .then(
          (projects) =>
            emit({
              type: "projects",
              projects: projects
                .filter((project) => !project.closed)
                .map(({ id, name, icon, color, hasUnread, waitingCount, lastActivityAt }) => ({
                  id,
                  name,
                  icon,
                  color,
                  hasUnread,
                  waitingCount,
                  lastActivityAt,
                })),
              problem: null,
              iconFont: claudeIconFontUrl(),
            }),
          (error: Error) =>
            emit({ type: "projects", projects: null, problem: error.message, iconFont: null }),
        );
      break;
    case "openProject":
      if (currentAgentId !== CLAUDE_ID) break;
      void openProjectsPane(cwd, message.projectId, page.theme()).catch((error: Error) =>
        send({ type: "toast", text: error.message }),
      );
      break;
    case "listModels":
      listModels();
      break;
    case "favorite": {
      try {
        send({ type: "favorites", keys: favorite(message.key, message.enabled) });
      } catch {
        send({ type: "toast", text: "Could not save favorites" });
      }
      break;
    }
    case "fork":
      void forkTo(message.agentId, message.handoff);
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
    case "copy":
      root.setClipboard(message.text);
      break;
    case "openLink":
      root.setClipboard(message.url);
      send({ type: "toast", text: "Link copied" });
      break;
    case "focusSubagent":
      subagents.focus(message.id);
      break;
    case "looked":
      threadClose?.activity();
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

attachPrIpc({
  webContents: view.webContents,
  cwd,
  theme: page.theme,
  sendDraft(text) {
    if (pageReady) send({ type: "draft", text });
    else draft = text;
    return true;
  },
  onCopy: (text) => root.setClipboard(text),
  onQuit: () => quit(),
});

view.webContents.on("render-process-gone", (_event, details) => {
  if (pageReady && details.reason !== "clean-exit" && !view.webContents.isDestroyed()) {
    pageReady = false;
    view.webContents.reload();
  }
});
view.webContents.on("did-start-navigation", (details) => {
  if (details.isMainFrame && !details.isSameDocument) pageReady = false;
});
view.webContents.on("did-finish-load", () => {
  debug?.note("info", { ...root.info, displayScale: root.displayScale });
});
