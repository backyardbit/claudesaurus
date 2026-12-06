import {
  Bot,
  ChevronRight,
  FilePlus,
  FileText,
  Globe,
  ListTodo,
  type LucideIcon,
  Pencil,
  Search,
  Sparkles,
  SquareTerminal,
  Wrench,
} from "lucide-react";
import { type ReactNode, useMemo, useState } from "react";
import type { ToolInput, ToolResponse } from "../../shared/meta";
import type { BackgroundCommand } from "../../shared/protocol";
import { basename, formatDuration } from "../format";
import { type Item, type ToolState, useAppState } from "../store";
import { CopyButton } from "./CodeBlock";
import {
  type DiffRow,
  DiffView,
  diffStats,
  patchHunks,
  rowsFromHunks,
  rowsFromTexts,
} from "./DiffView";
import { HtmlPreview } from "./HtmlPreview";
import { Markdown } from "./Markdown";
import { Output } from "./Output";

type Summary = {
  icon: LucideIcon;
  label: string;
  detail: string;
  mono?: boolean;
  badge?: string;
};

function summarize(tool: ToolState): Summary {
  const { input } = tool;
  const file = input.file_path ?? input.notebook_path;
  switch (tool.toolName) {
    case "Read":
      return { icon: FileText, label: "Read", detail: file ? basename(file) : "", mono: true };
    case "Write":
      return { icon: FilePlus, label: "Write", detail: file ? basename(file) : "", mono: true };
    case "Edit":
    case "MultiEdit":
    case "NotebookEdit":
      return { icon: Pencil, label: "Edit", detail: file ? basename(file) : "", mono: true };
    case "Bash": {
      const description = input.description;
      const command = input.command ?? "";
      return {
        icon: SquareTerminal,
        label: "Bash",
        detail: description ?? command.split("\n")[0] ?? "",
        mono: !description,
      };
    }
    case "Grep":
      return {
        icon: Search,
        label: "Search",
        detail: `“${input.pattern ?? ""}”`,
        mono: true,
      };
    case "Glob":
      return {
        icon: Search,
        label: "Find",
        detail: input.pattern ?? "",
        mono: true,
      };
    case "WebFetch":
      return { icon: Globe, label: "Fetch", detail: input.url ?? "", mono: true };
    case "WebSearch":
      return { icon: Globe, label: "Web search", detail: input.query ?? "" };
    case "Task":
    case "Agent":
      return {
        icon: Bot,
        label: "Agent",
        detail: input.description ?? tool.title,
        badge: input.subagent_type,
      };
    case "TodoWrite":
      return { icon: ListTodo, label: "Todo", detail: todoProgress(input) };
    case "Skill":
      return { icon: Sparkles, label: "Skill", detail: input.skill ?? tool.title };
    default:
      return summarizeKind(tool);
  }
}

export function toolFile({ input, locations, content }: ToolState) {
  const diff = content.find((entry) => entry.type === "diff");
  return input.file_path ?? input.notebook_path ?? locations[0]?.path ?? diff?.path;
}

function isCommand(tool: ToolState) {
  return tool.toolName === "Bash" || (tool.kind === "execute" && tool.input.command !== undefined);
}

function summarizeKind(tool: ToolState): Summary {
  const { input, kind, title } = tool;
  const file = toolFile(tool);
  if (isCommand(tool)) {
    const detail = input.description ?? input.command?.split("\n")[0] ?? title;
    return { icon: SquareTerminal, label: "Shell", detail, mono: !input.description };
  }
  if (kind === "read" && file) {
    return { icon: FileText, label: "Read", detail: basename(file), mono: true };
  }
  if (kind === "edit" && file) {
    return { icon: Pencil, label: "Edit", detail: basename(file), mono: true };
  }
  if (kind === "search") {
    return { icon: Search, label: "Search", detail: input.pattern ?? input.query ?? title };
  }
  if (kind === "fetch") {
    return { icon: Globe, label: "Fetch", detail: input.url ?? input.query ?? title };
  }
  return { icon: Wrench, label: tool.toolName ?? "Tool", detail: title };
}

export function toolDetail(tool: ToolState) {
  return summarize(tool).detail;
}

function todoProgress({ todos }: ToolInput) {
  if (!todos) return "";
  const done = todos.filter((todo) => todo.status === "completed").length;
  return `${done}/${todos.length}`;
}

function contentText(tool: ToolState) {
  const parts: string[] = [];
  for (const entry of tool.content) {
    if (entry.type === "content" && entry.content.type === "text") parts.push(entry.content.text);
  }
  return parts.join("\n");
}

function stripFence(text: string) {
  const match = /^```[a-z]*\n([\s\S]*?)\n?```\s*$/.exec(text.trim());
  return match?.[1] ?? text;
}

function bashOutput(tool: ToolState) {
  const stdout = tool.response?.stdout;
  const stderr = tool.response?.stderr;
  if (stdout !== undefined || stderr !== undefined) {
    return { stdout: stdout ?? "", stderr: stderr ?? "" };
  }
  if (tool.status === "pending" || tool.status === "in_progress") return { stdout: "", stderr: "" };
  const text = tool.output ?? stripFence(contentText(tool));
  return tool.status === "failed" ? { stdout: "", stderr: text } : { stdout: text, stderr: "" };
}

function backgroundMeta({ awaited, endedAt, startedAt }: BackgroundCommand) {
  if (endedAt === null) {
    return (
      <span className="background-state">{awaited ? "Waiting on it" : "In the background"}</span>
    );
  }
  return <span>Ran in the background · {formatDuration(endedAt - startedAt)}</span>;
}

function diffRows(response: ToolResponse | null, content: ToolState["content"]) {
  const hunks = patchHunks(response);
  if (hunks) return rowsFromHunks(hunks);
  const rows: DiffRow[] = [];
  for (const entry of content) {
    if (entry.type === "diff") rows.push(...rowsFromTexts(entry.oldText ?? null, entry.newText));
  }
  return rows;
}

export function writtenPage(tool: ToolState) {
  if (tool.toolName !== "Write") return null;
  const file = tool.input.file_path ?? "";
  if (!/\.(html?|svg)$/i.test(file)) return null;
  return tool.input.content ?? null;
}

function resultCount(tool: ToolState) {
  const files = tool.response?.numFiles;
  if (files !== undefined) return `${files} ${files === 1 ? "file" : "files"}`;
  const lines = tool.response?.numLines;
  if (lines !== undefined) return `${lines} ${lines === 1 ? "line" : "lines"}`;
  return null;
}

const SELF_DESCRIBING = new Set([
  "Read",
  "Grep",
  "Glob",
  "WebFetch",
  "WebSearch",
  "TodoWrite",
  "Skill",
]);

function genericBody(tool: ToolState) {
  const output = tool.output ?? stripFence(contentText(tool));
  const described = tool.toolName !== null && SELF_DESCRIBING.has(tool.toolName);
  const input =
    described || tool.rawInput === undefined ? "" : JSON.stringify(tool.rawInput, null, 2);
  const showInput = input !== "" && input !== "{}";
  if (!output && !showInput) return null;
  return (
    <>
      {showInput && <Output text={input} />}
      {output && <Output text={output} tone={tool.status === "failed" ? "error" : "normal"} />}
    </>
  );
}

const SHORTEST_MS = 10;

type ToolCallProps = {
  tool: ToolState;
  holdsPrompt: boolean;
  renderChildren(items: Item[]): ReactNode;
};

function isEditCall(tool: ToolState) {
  return tool.kind === "edit" || tool.content.some((entry) => entry.type === "diff");
}

export function editStats(tool: ToolState) {
  return diffStats(isEditCall(tool) ? diffRows(tool.response, tool.content) : []);
}

export function showsChildren(tool: ToolState) {
  return !isEditCall(tool) && tool.toolName !== "Bash" && tool.children.length > 0;
}

export function ToolCall({ tool, holdsPrompt, renderChildren }: ToolCallProps) {
  const summary = summarize(tool);
  const Icon = summary.icon;
  const active = tool.status === "pending" || tool.status === "in_progress";
  const failed = tool.status === "failed";
  const isEdit = isEditCall(tool);
  const isBash = isCommand(tool);
  const background = useAppState(
    (state) => state.background.find((command) => command.id === tool.toolCallId) ?? null,
  );
  const [open, setOpen] = useState(false);
  const [preview, setPreview] = useState(false);
  const { response, content } = tool;
  const rows = useMemo(
    () => (isEdit ? diffRows(response, content) : []),
    [isEdit, response, content],
  );

  const proposal = tool.kind === "switch_mode" ? contentText(tool).trim() : "";
  const expanded = (holdsPrompt && proposal === "") || open;

  let meta: ReactNode = null;
  let body: ReactNode = null;

  if (isEdit) {
    const stats = diffStats(rows);
    const page = writtenPage(tool);
    meta = (
      <>
        {page !== null && !active && (
          <button
            type="button"
            className="link-button"
            onClick={(event) => {
              event.stopPropagation();
              setPreview(!(preview && expanded));
              setOpen(true);
            }}
          >
            {preview && expanded ? "Show diff" : "Preview"}
          </button>
        )}
        {stats.added > 0 && <span className="added">+{stats.added}</span>}
        {stats.removed > 0 && <span className="removed">−{stats.removed}</span>}
      </>
    );
    if (preview && page !== null)
      body = (
        <div className="card page-preview">
          <HtmlPreview html={page} />
        </div>
      );
    else if (rows.length > 0) body = <DiffView rows={rows} />;
  } else if (isBash) {
    const command = tool.input.command ?? "";
    const { stdout, stderr } = bashOutput(tool);
    body = (
      <>
        {command && (
          <div className="card command">
            <pre>
              {Array.from(command.matchAll(/\S+|\s+/g), (match) =>
                /\s/.test(match[0]) ? match[0] : <span key={match.index}>{match[0]}</span>,
              )}
            </pre>
            <CopyButton text={command} />
          </div>
        )}
        {stdout && <Output text={stdout} />}
        {stderr && <Output text={stderr} tone="error" />}
      </>
    );
    if (background) meta = backgroundMeta(background);
    else if (!active && tool.endedAt !== null) {
      meta = (
        <>
          {failed && <span className="removed">Failed</span>}
          {tool.timed && tool.endedAt - tool.startedAt >= SHORTEST_MS && (
            <span>{formatDuration(tool.endedAt - tool.startedAt)}</span>
          )}
        </>
      );
    }
  } else if (proposal) {
    body = (
      <div className="permission-plan">
        <Markdown text={proposal} streaming={false} />
      </div>
    );
  } else if (tool.children.length > 0) {
    meta = <span>{tool.children.length} steps</span>;
    body = <div className="nested">{renderChildren(tool.children)}</div>;
  } else {
    meta = resultCount(tool);
    body = genericBody(tool);
  }

  const expandable = body !== null;

  return (
    <div className={`tool ${failed ? "failed" : ""}`}>
      <button
        type="button"
        className="tool-row"
        disabled={!expandable}
        onClick={() => setOpen(!expanded)}
      >
        <span className={`tool-icon ${active || background?.endedAt === null ? "active" : ""}`}>
          <Icon size={15} />
        </span>
        <span className="tool-label">{summary.label}</span>
        {summary.badge && <span className="badge">{summary.badge}</span>}
        <span className={`tool-detail ${summary.mono ? "mono" : ""}`}>{summary.detail}</span>
        {expandable && <ChevronRight size={13} className={`chevron ${expanded ? "open" : ""}`} />}
        <span className="tool-meta">{meta}</span>
      </button>
      {expanded && body}
    </div>
  );
}
