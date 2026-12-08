import {
  ArrowUpRight,
  CircleHelp,
  CornerDownLeft,
  CornerUpRight,
  GitBranch,
  Hand,
  SquareTerminal,
} from "lucide-react";
import { type CSSProperties, useMemo } from "react";
import { z } from "zod";
import type { SubagentInfo, SubagentStatus } from "../../shared/protocol";
import { BACKGROUND_TAG, isLive, PARENT_TAG, UPDATE_TAG } from "../../shared/subagents";
import { formatDuration } from "../format";
import { rootOf, type ToolState, useActions, useAppState } from "../store";
import { Markdown } from "./Markdown";

const SPAWN_NAME = /claudesaurus(?:__|: |_|\.)spawn_subagent$/;
const MESSAGE_NAME = /claudesaurus(?:__|: |_|\.)message_subagent$/;
const SPAWNED_ID = /Started subagent (block:[\w-]+)/;
const UPDATE_LINE =
  /^Subagent "(.*)" \((.+?), (block:[\w-]+)\) (finished|failed|was closed|is waiting|asks:)/gm;
const BACKGROUND_LINE = /^Command "(.*)" \((.+?)\) (?:exited with code (-?\d+)|finished)\./gm;
const QUESTION_END = "\n\nAnswer it with message_subagent";

const McpArgs = z.object({
  agent: z.string().optional(),
  title: z.string().optional(),
  id: z.string().optional(),
  text: z.string().optional(),
});
const McpInputSchema = z
  .union([z.object({ arguments: McpArgs }).transform((i) => i.arguments), McpArgs])
  .catch({});

export const isSpawnCall = (tool: ToolState) =>
  SPAWN_NAME.test(tool.toolName ?? "") || SPAWN_NAME.test(tool.title);
export const isMessageCall = (tool: ToolState) =>
  MESSAGE_NAME.test(tool.toolName ?? "") || MESSAGE_NAME.test(tool.title);
export const isSubagentUpdate = (text: string) => text.startsWith(UPDATE_TAG);
export const isBackgroundUpdate = (text: string) => text.startsWith(BACKGROUND_TAG);
export const isParentMessage = (text: string) => text.startsWith(PARENT_TAG);

function toolText(tool: ToolState) {
  return [
    tool.output ?? "",
    ...tool.content.flatMap((e) =>
      e.type === "content" && e.content.type === "text" ? [e.content.text] : [],
    ),
  ].join("\n");
}

const STATUS_LABELS = {
  starting: "Starting",
  working: "Working",
  blocked: "Needs you",
  done: "Done",
  failed: "Failed",
  asking: "Asking",
  cancelled: "Stopped",
  closed: "Closed",
} satisfies Record<SubagentStatus, string>;

function statusLabel(status: SubagentStatus, subagent: SubagentInfo | null) {
  return status === "done" && subagent?.endedAt
    ? `Done · ${formatDuration(subagent.endedAt - subagent.startedAt)}`
    : STATUS_LABELS[status];
}

const LOGO_URLS = new Map(
  Object.entries(
    import.meta.glob<string>("../agents/*.svg", { eager: true, import: "default" }),
  ).map(([path, url]) => [path.slice(path.lastIndexOf("/") + 1, -4), url]),
);

const MASK_LOGOS = new Set(["grok", "cursor", "opencode", "pi"]);

type LogoStyle = CSSProperties & Record<"--logo", string>;

export function AgentMark({ agentId, name }: { agentId: string | null; name: string }) {
  const logo = agentId?.replace(/-(?:acp|build|code)$/, "");
  const url = logo ? LOGO_URLS.get(logo) : undefined;
  if (logo && url) {
    const style: LogoStyle = { "--logo": `url("${url}")` };
    return (
      <span className="agent-mark" title={name}>
        <span
          className="agent-logo"
          data-mask={MASK_LOGOS.has(logo) ? "" : undefined}
          style={style}
        />
      </span>
    );
  }
  return <span className="agent-mark">{name.slice(0, 1).toUpperCase()}</span>;
}

export function SubagentCard({ tool }: { tool: ToolState }) {
  const text = toolText(tool);
  const id = SPAWNED_ID.exec(text)?.[1] ?? null;
  const subagents = useAppState((s) => s.subagents);
  const actions = useActions();
  const subagent = id ? (subagents.find((c) => c.id === id) ?? null) : null;
  const input = McpInputSchema.parse(tool.rawInput);
  const failedToStart = id === null && tool.status === "failed";
  const status: SubagentStatus = subagent
    ? subagent.status
    : failedToStart
      ? "failed"
      : id
        ? "closed"
        : "starting";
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

export function BackgroundRail() {
  const subagents = useAppState((s) => s.subagents);
  const background = useAppState((s) => s.background);
  const items = useAppState((s) => s.items);
  const actions = useActions();
  const live = subagents.filter(isLive);
  const commands = useMemo(() => background.filter((c) => c.endedAt === null), [background]);
  if (live.length === 0 && commands.length === 0) return null;
  return (
    <nav className="subagent-rail" aria-label="Background work">
      {live.map((sub) => (
        <button
          key={sub.id}
          type="button"
          className="rail-item"
          data-status={sub.status}
          aria-label={`${sub.title}, ${statusLabel(sub.status, sub)}`}
          onClick={() => actions.focusSubagent(sub.id)}
        >
          <AgentMark agentId={sub.agentId} name={sub.agentName} />
          <span className="rail-flyout">
            <strong>{sub.title}</strong>
            <span className="dim">
              {sub.agentName} · {statusLabel(sub.status, sub)}
            </span>
            {sub.activity && <span className="mono dim">{sub.activity}</span>}
          </span>
        </button>
      ))}
      {commands.map((cmd) => {
        const name = cmd.description ?? cmd.command?.split("\n")[0] ?? "Command";
        const state = cmd.awaited ? "Waiting on it" : "Running in the background";
        return (
          <button
            key={cmd.id}
            type="button"
            className="rail-item"
            data-status="working"
            aria-label={`${name}, ${state.toLowerCase()}`}
            onClick={() =>
              document
                .querySelector(`[data-tool="${CSS.escape(rootOf(items, cmd.id) ?? cmd.id)}"]`)
                ?.scrollIntoView({ block: "center" })
            }
          >
            <span className="agent-mark">
              <SquareTerminal size={13} />
            </span>
            <span className="rail-flyout">
              <strong>{name}</strong>
              <span className="dim">{state}</span>
              {cmd.description && cmd.command && (
                <span className="mono dim">{cmd.command.split("\n")[0]}</span>
              )}
            </span>
          </button>
        );
      })}
    </nav>
  );
}

const UPDATE_STATUSES = new Map<string, SubagentStatus>([
  ["finished", "done"],
  ["failed", "failed"],
  ["is waiting", "blocked"],
  ["asks:", "asking"],
]);

export function updateRows(text: string) {
  return Array.from(text.matchAll(UPDATE_LINE), (m) => ({
    title: m[1] ?? "",
    agentName: m[2] ?? "",
    id: m[3] ?? "",
    status: UPDATE_STATUSES.get(m[4] ?? "") ?? "closed",
    question:
      m[4] === "asks:"
        ? (text
            .slice((m.index ?? 0) + m[0].length)
            .split(QUESTION_END)[0]
            ?.trim() ?? null)
        : null,
  }));
}

export function SubagentUpdate({ text }: { text: string }) {
  const subagents = useAppState((s) => s.subagents);
  const actions = useActions();
  const rows = updateRows(text);
  if (rows.length === 0) return null;
  return (
    <div className="subagent-update">
      {rows.map((row) => {
        const reachable = subagents.some((s) => s.id === row.id && s.status !== "closed");
        const verb =
          row.status === "blocked"
            ? "Needs you:"
            : row.status === "asking"
              ? "Question from"
              : row.status === "done"
                ? "Reply from"
                : "Result of";
        return (
          <button
            key={row.id}
            type="button"
            className="subagent-update-row"
            data-status={row.status}
            disabled={!reachable}
            onClick={() => actions.focusSubagent(row.id)}
          >
            {row.status === "blocked" ? (
              <Hand size={13} />
            ) : row.status === "asking" ? (
              <CircleHelp size={13} />
            ) : (
              <CornerDownLeft size={13} />
            )}
            <span>
              {verb} <strong>{row.title}</strong>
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

export function backgroundRows(text: string) {
  return Array.from(text.matchAll(BACKGROUND_LINE), (m) => ({
    label: m[1] ?? "",
    id: m[2] ?? "",
    exitCode: m[3] === undefined ? null : Number(m[3]),
  }));
}

export function BackgroundUpdate({ text }: { text: string }) {
  const rows = backgroundRows(text);
  if (rows.length === 0) return null;
  return (
    <div className="subagent-update">
      {rows.map((row) => (
        <div
          key={row.id}
          className="subagent-update-row"
          data-status={row.exitCode !== null && row.exitCode !== 0 ? "failed" : "done"}
        >
          <SquareTerminal size={13} />
          <span>
            Finished: <strong>{row.label}</strong>
          </span>
          {row.exitCode !== null && <span className="dim">exit {row.exitCode}</span>}
        </div>
      ))}
    </div>
  );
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

export function MessageCall({ tool }: { tool: ToolState }) {
  const subagents = useAppState((s) => s.subagents);
  const actions = useActions();
  const input = McpInputSchema.parse(tool.rawInput);
  const subagent = subagents.find((c) => c.id === input.id) ?? null;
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
