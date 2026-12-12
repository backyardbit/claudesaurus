import { guardianReview } from "../shared/guardian";
import type { MainMessage } from "../shared/protocol";
import { clip } from "./util";

const CLAUDE_APP = "claude-code";
const AGENT_APPS = new Map([
  ["claude-acp", CLAUDE_APP],
  ["codex-acp", "codex"],
  ["grok-build", "grok-build"],
  ["antigravity-acp", "agy"],
  ["gemini", "gemini"],
  ["cursor", "cursor-agent"],
  ["opencode", "opencode"],
]);

const APP_PATTERN = /^[A-Za-z0-9_.+-]{1,32}$/;
const MAX_TEXT_LENGTH = 200;
const ACTIVITY_INTERVAL_MS = 2000;

export const CLEAR_STATUS = "\x1b]7501;state=clear\x1b\\";

export type StatusReport =
  | { state: "idle" }
  | { state: "working"; message: string | null }
  | { state: "blocked"; message: string }
  | { state: "done"; message: string }
  | { state: "error"; message: string };

export const statusApp = (agentId: string) =>
  AGENT_APPS.get(agentId) ?? (APP_PATTERN.test(agentId) ? agentId : CLAUDE_APP);

const oneLine = (text: string) =>
  clip(
    text
      .replace(/\p{Cc}+/gu, " ")
      .replace(/\s+/g, " ")
      .trim(),
    MAX_TEXT_LENGTH,
  );

export function encodeStatus(report: StatusReport, app = CLAUDE_APP) {
  const pairs = [`state=${report.state}`, `app=${app}`];
  if (report.state === "blocked") pairs.push("kind=permission");
  if ("message" in report && report.message) {
    pairs.push(`msg=${Buffer.from(oneLine(report.message), "utf8").toString("base64")}`);
  }
  return `\x1b]7501;${pairs.join(":")}\x1b\\`;
}

export function encodeNotification(title: string, body: string) {
  const field = (text: string) => oneLine(text).replaceAll(";", ",");
  return `\x1b]777;notify;${field(title)};${field(body)}\x1b\\`;
}

export function createStatusReporter(write: (sequence: string) => void, now = Date.now) {
  let focused: boolean | null = null;
  let running = false;
  let title: string | null = null;
  let agentName = "Claude";
  let app = CLAUDE_APP;
  let activity: string | null = null;
  let activityReportedAt = Number.NEGATIVE_INFINITY;
  let lastSequence = "";
  let lastState: StatusReport["state"] | null = null;
  let sessionId: string | null = null;
  const waiting = new Map<string, string>();
  let held: string | null = null;

  function report(status: StatusReport) {
    const sequence = encodeStatus(status, app);
    if (sequence === lastSequence) return;
    lastSequence = sequence;
    lastState = status.state;
    write(sequence);
  }

  function notify(body: string) {
    if (focused === false) write(encodeNotification(title ?? "Claudesaurus", body));
  }

  function reportProgress() {
    const [question] = waiting.values();
    if (question !== undefined) report({ state: "blocked", message: question });
    else if (running) report({ state: "working", message: activity ?? title });
    else if (lastState === "blocked") report({ state: "idle" });
  }

  function finish(stopReason: string) {
    running = false;
    waiting.clear();
    if (held !== null && stopReason !== "error") {
      report({ state: "working", message: held });
    } else if (stopReason === "cancelled" || (stopReason !== "error" && focused === true)) {
      report({ state: "idle" });
    } else if (stopReason === "error") {
      report({ state: "error", message: "The turn failed" });
      notify("The turn failed");
    } else {
      report({ state: "done", message: title ?? `${agentName} finished` });
      notify(`${agentName} finished`);
    }
  }

  return {
    observe(message: MainMessage) {
      switch (message.type) {
        case "connecting":
          agentName = message.agent.name;
          app = statusApp(message.agent.id);
          running = false;
          waiting.clear();
          report({ state: "idle" });
          break;
        case "session":
          sessionId = message.session.sessionId;
          agentName = message.session.agent.name;
          running = false;
          waiting.clear();
          title = null;
          report({ state: "idle" });
          break;
        case "turnStarted":
          if (sessionId !== null && message.sessionId !== sessionId) break;
          running = true;
          activity = null;
          reportProgress();
          break;
        case "update": {
          const { update } = message;
          if (update.sessionUpdate === "session_info_update" && update.title) title = update.title;
          if (
            !running ||
            (update.sessionUpdate !== "tool_call" && update.sessionUpdate !== "tool_call_update") ||
            !update.title ||
            now() - activityReportedAt < ACTIVITY_INTERVAL_MS
          ) {
            break;
          }
          const review = guardianReview(update);
          activity = review ? `${review.label} ${review.detail}` : update.title;
          activityReportedAt = now();
          reportProgress();
          break;
        }
        case "permissionRequest":
        case "question": {
          const isPerm = message.type === "permissionRequest";
          const id = isPerm ? message.requestId : message.question.requestId;
          const text = isPerm
            ? (message.toolCall.title ?? `${agentName} needs permission`)
            : message.question.message;
          waiting.set(id, text);
          reportProgress();
          notify(`${isPerm ? "Needs permission" : "Asks"}: ${text}`);
          break;
        }
        case "permissionClosed":
        case "questionClosed":
          if (waiting.delete(message.requestId)) reportProgress();
          break;
        case "turnEnded":
          if (sessionId === null || message.sessionId === sessionId) finish(message.stopReason);
          break;
        case "error":
          if (!message.fatal) break;
          running = false;
          waiting.clear();
          report({
            state: "error",
            message: message.message.split("\n")[0] ?? `${agentName} stopped`,
          });
          notify(`${agentName} stopped`);
          break;
        default:
          break;
      }
    },
    hold(label: string | null) {
      const before = held;
      held = label;
      if (running || label === before) return;
      if (label !== null) report({ state: "working", message: label });
      else finish("end_turn");
    },
    focus(isFocused: boolean) {
      focused = isFocused;
      if (isFocused && lastState === "done") report({ state: "idle" });
    },
    clear() {
      write(CLEAR_STATUS);
    },
  };
}
