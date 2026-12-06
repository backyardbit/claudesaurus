import {
  ArrowUpRight,
  CircleHelp,
  CornerDownLeft,
  CornerUpRight,
  GitBranch,
  Hand,
  SquareTerminal,
} from "lucide-react";
import { useMemo } from "react";
import { z } from "zod";
import type { SubagentInfo, SubagentStatus } from "../../shared/protocol";
import { BACKGROUND_TAG, isLive, PARENT_TAG, UPDATE_TAG } from "../../shared/subagents";
import { formatDuration } from "../format";
import { rootOf, type ToolState, useActions, useAppState } from "../store";
import { Markdown } from "./Markdown";

const SPAWN_NAME = /claudesaurus(?:__|: |_|\.)spawn_subagent$/;

export function isSpawnCall(tool: ToolState) {
  return SPAWN_NAME.test(tool.toolName ?? "") || SPAWN_NAME.test(tool.title);
}

const SPAWNED_ID = /Started subagent (block:[\w-]+)/;

function toolText(tool: ToolState) {
  const parts = [tool.output ?? ""];
  for (const entry of tool.content) {
    if (entry.type === "content" && entry.content.type === "text") parts.push(entry.content.text);
  }
  return parts.join("\n");
}

const SpawnArgumentsSchema = z.object({
  agent: z.string().optional(),
  title: z.string().optional(),
});

const SpawnInputSchema = z
  .union([
    z.object({ arguments: SpawnArgumentsSchema }).transform((input) => input.arguments),
    SpawnArgumentsSchema,
  ])
  .catch({});

function statusLabel(status: SubagentStatus, subagent: SubagentInfo | null) {
  switch (status) {
    case "starting":
      return "Starting";
    case "working":
      return "Working";
    case "blocked":
      return "Needs you";
    case "done":
      return subagent?.endedAt
        ? `Done · ${formatDuration(subagent.endedAt - subagent.startedAt)}`
        : "Done";
    case "failed":
      return "Failed";
    case "asking":
      return "Asking";
    case "cancelled":
      return "Stopped";
    case "closed":
      return "Closed";
  }
}

const LOGOS = new Map([
  ["claude-acp", "claude"],
  ["claude", "claude"],
  ["codex-acp", "codex"],
  ["codex", "codex"],
  ["grok-build", "grok"],
  ["grok", "grok"],
  ["antigravity-acp", "antigravity"],
  ["antigravity", "antigravity"],
  ["cursor", "cursor"],
  ["opencode", "opencode"],
  ["kiro", "kiro"],
  ["muse-code", "muse"],
  ["muse", "muse"],
  ["pi-acp", "pi"],
  ["pi", "pi"],
]);

export function AgentMark({ agentId, name }: { agentId: string | null; name: string }) {
  const logo = agentId ? LOGOS.get(agentId) : undefined;
  if (logo) {
    return (
      <span className="agent-mark" title={name}>
        <span className="agent-logo" data-logo={logo} />
      </span>
    );
  }
  return <span className="agent-mark">{name.slice(0, 1).toUpperCase()}</span>;
}

export function SubagentCard({ tool }: { tool: ToolState }) {
  const text = toolText(tool);
  const id = SPAWNED_ID.exec(text)?.[1] ?? null;
  const subagents = useAppState((state) => state.subagents);
  const actions = useActions();
  const subagent = id ? (subagents.find((candidate) => candidate.id === id) ?? null) : null;
  const input = SpawnInputSchema.parse(tool.rawInput);
  const failedToStart = id === null && tool.status === "failed";
  let status: SubagentStatus = "starting";
  if (subagent) status = subagent.status;
  else if (failedToStart) status = "failed";
  else if (id) status = "closed";
  const name = subagent?.agentName ?? input.agent ?? "Subagent";
  const activity = failedToStart ? text.trim() : (subagent?.activity ?? null);
  const reachable = subagent !== null && status !== "closed";
  return (
    <button
      type="button"
      className="subagent-card"
      data-status={status}
      disabled={!reachable}
      title={reachable ? `Go to ${name}'s pane` : undefined}
      onClick={() => subagent && actions.focusSubagent(subagent.id)}
    >
      <AgentMark agentId={subagent?.agentId ?? input.agent ?? null} name={name} />
      <span className="subagent-title">{subagent?.title ?? input.title ?? "Subagent"}</span>
      <span className="subagent-agent dim">{name}</span>
      {subagent?.branch && (
        <span className="subagent-branch mono" title={`Works on branch ${subagent.branch}`}>
          <GitBranch size={11} />
          {subagent.branch.replace(/^claudesaurus\//, "")}
        </span>
      )}
      <span className="subagent-activity mono">{activity}</span>
      <span className="subagent-status">
        <span className="status-dot" />
        {statusLabel(status, subagent)}
      </span>
      {reachable && (
        <span className="subagent-open">
          Open <ArrowUpRight size={12} />
        </span>
      )}
    </button>
  );
}

function reveal(toolCallId: string) {
  document
    .querySelector(`[data-tool="${CSS.escape(toolCallId)}"]`)
    ?.scrollIntoView({ block: "center" });
}

export function BackgroundRail() {
  const subagents = useAppState((state) => state.subagents);
  const background = useAppState((state) => state.background);
  const items = useAppState((state) => state.items);
  const actions = useActions();
  const live = subagents.filter(isLive);
  const commands = useMemo(
    () => background.filter((command) => command.endedAt === null),
    [background],
  );
  if (live.length === 0 && commands.length === 0) return null;
  return (
    <nav className="subagent-rail" aria-label="Background work">
      {live.map((subagent) => (
        <button
          key={subagent.id}
          type="button"
          className="rail-item"
          data-status={subagent.status}
          aria-label={`${subagent.title}, ${statusLabel(subagent.status, subagent)}`}
          onClick={() => actions.focusSubagent(subagent.id)}
        >
          <AgentMark agentId={subagent.agentId} name={subagent.agentName} />
          <span className="rail-flyout">
            <strong>{subagent.title}</strong>
            <span className="dim">
              {subagent.agentName} · {statusLabel(subagent.status, subagent)}
            </span>
            {subagent.activity && <span className="mono dim">{subagent.activity}</span>}
          </span>
        </button>
      ))}
      {commands.map((command) => {
        const name = command.description ?? command.command?.split("\n")[0] ?? "Command";
        const state = command.awaited ? "Waiting on it" : "Running in the background";
        return (
          <button
            key={command.id}
            type="button"
            className="rail-item"
            data-status="working"
            aria-label={`${name}, ${state.toLowerCase()}`}
            onClick={() => reveal(rootOf(items, command.id) ?? command.id)}
          >
            <span className="agent-mark">
              <SquareTerminal size={13} />
            </span>
            <span className="rail-flyout">
              <strong>{name}</strong>
              <span className="dim">{state}</span>
              {command.description && command.command && (
                <span className="mono dim">{command.command.split("\n")[0]}</span>
              )}
            </span>
          </button>
        );
      })}
    </nav>
  );
}

const UPDATE_LINE =
  /^Subagent "(.*)" \((.+?), (block:[\w-]+)\) (finished|failed|was closed|is waiting|asks:)/gm;

const QUESTION_END = "\n\nAnswer it with message_subagent";

export function isSubagentUpdate(text: string) {
  return text.startsWith(UPDATE_TAG);
}

const UPDATE_STATUSES = new Map<string, SubagentStatus>([
  ["finished", "done"],
  ["failed", "failed"],
  ["is waiting", "blocked"],
  ["asks:", "asking"],
]);

function updateStatus(word: string): SubagentStatus {
  return UPDATE_STATUSES.get(word) ?? "closed";
}

function updateVerb(status: SubagentStatus) {
  if (status === "blocked") return "Needs you:";
  if (status === "asking") return "Question from";
  return status === "done" ? "Reply from" : "Result of";
}

export function updateRows(text: string) {
  return Array.from(text.matchAll(UPDATE_LINE), (match) => ({
    title: match[1] ?? "",
    agentName: match[2] ?? "",
    id: match[3] ?? "",
    status: updateStatus(match[4] ?? ""),
    question:
      match[4] === "asks:"
        ? (text
            .slice((match.index ?? 0) + match[0].length)
            .split(QUESTION_END)[0]
            ?.trim() ?? null)
        : null,
  }));
}

function updateIcon(status: SubagentStatus) {
  if (status === "blocked") return <Hand size={13} />;
  if (status === "asking") return <CircleHelp size={13} />;
  return <CornerDownLeft size={13} />;
}

export function SubagentUpdate({ text }: { text: string }) {
  const subagents = useAppState((state) => state.subagents);
  const zen = useAppState((state) => state.zen);
  const actions = useActions();
  const rows = updateRows(text).filter((row) => !zen || row.status !== "asking");
  if (rows.length === 0) return null;
  return (
    <div className="subagent-update">
      {rows.map((row) => {
        const reachable = subagents.some(
          (subagent) => subagent.id === row.id && subagent.status !== "closed",
        );
        return (
          <button
            key={row.id}
            type="button"
            className="subagent-update-row"
            data-status={row.status}
            disabled={!reachable}
            onClick={() => actions.focusSubagent(row.id)}
          >
            {updateIcon(row.status)}
            <span>
              {updateVerb(row.status)} <strong>{row.title}</strong>
            </span>
            {row.question ? (
              <span className="subagent-question">{row.question}</span>
            ) : (
              <span className="dim">
                {row.agentName} · {statusLabel(row.status, null)}
              </span>
            )}
          </button>
        );
      })}
    </div>
  );
}

const BACKGROUND_LINE = /^Command "(.*)" \((.+?)\) (?:exited with code (-?\d+)|finished)\./gm;

export function isBackgroundUpdate(text: string) {
  return text.startsWith(BACKGROUND_TAG);
}

export function backgroundRows(text: string) {
  return Array.from(text.matchAll(BACKGROUND_LINE), (match) => ({
    label: match[1] ?? "",
    id: match[2] ?? "",
    exitCode: match[3] === undefined ? null : Number(match[3]),
  }));
}

export function BackgroundUpdate({ text }: { text: string }) {
  const rows = backgroundRows(text);
  if (rows.length === 0) return null;
  return (
    <div className="subagent-update">
      {rows.map((row) => {
        const failed = row.exitCode !== null && row.exitCode !== 0;
        return (
          <div
            key={row.id}
            className="subagent-update-row"
            data-status={failed ? "failed" : "done"}
          >
            <SquareTerminal size={13} />
            <span>
              Finished: <strong>{row.label}</strong>
            </span>
            {row.exitCode !== null && <span className="dim">exit {row.exitCode}</span>}
          </div>
        );
      })}
    </div>
  );
}

export function isParentMessage(text: string) {
  return text.startsWith(PARENT_TAG);
}

export function ParentMessage({ text }: { text: string }) {
  const body = text
    .slice(PARENT_TAG.length)
    .replace(/<\/parent-message>\s*$/, "")
    .trim();
  return (
    <div className="parent-message">
      <div className="parent-message-label">
        <CornerDownLeft size={13} /> From parent
      </div>
      <Markdown text={body} streaming={false} />
    </div>
  );
}

const MESSAGE_NAME = /claudesaurus(?:__|: |_|\.)message_subagent$/;

export function isMessageCall(tool: ToolState) {
  return MESSAGE_NAME.test(tool.toolName ?? "") || MESSAGE_NAME.test(tool.title);
}

const MessageArgumentsSchema = z.object({ id: z.string().optional(), text: z.string().optional() });

const MessageInputSchema = z
  .union([
    z.object({ arguments: MessageArgumentsSchema }).transform((input) => input.arguments),
    MessageArgumentsSchema,
  ])
  .catch({});

export function MessageCall({ tool }: { tool: ToolState }) {
  const subagents = useAppState((state) => state.subagents);
  const actions = useActions();
  const input = MessageInputSchema.parse(tool.rawInput);
  const subagent = subagents.find((candidate) => candidate.id === input.id) ?? null;
  const failed = tool.status === "failed";
  return (
    <button
      type="button"
      className="subagent-update-row subagent-message"
      data-status={failed ? "failed" : "working"}
      disabled={!subagent || subagent.status === "closed"}
      title={failed ? toolText(tool).trim() : input.text}
      onClick={() => subagent && actions.focusSubagent(subagent.id)}
    >
      <CornerUpRight size={13} />
      <span>
        {failed ? "Could not message" : "Message to"}{" "}
        <strong>{subagent?.title ?? "subagent"}</strong>
      </span>
      <span className="subagent-question">{input.text}</span>
    </button>
  );
}
