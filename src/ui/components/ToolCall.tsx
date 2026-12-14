import { diffLines } from "diff";
import {
  Bot,
  ChevronDown,
  ChevronRight,
  FilePlus,
  FileText,
  Globe,
  ListTodo,
  type LucideIcon,
  Pencil,
  Search,
  Shield,
  Sparkles,
  SquareTerminal,
  Wrench,
} from "lucide-react";
import { createContext, type ReactNode, useContext, useMemo, useState } from "react";
import { guardianReview } from "../../shared/guardian";
import type { ToolResponse } from "../../shared/meta";
import type { BackgroundCommand } from "../../shared/protocol";
import { basename, formatDuration } from "../format";
import type { Item, ToolState } from "../store";
import { CopyButton } from "./CodeBlock";
import { HtmlPreview } from "./HtmlPreview";
import { Markdown } from "./Markdown";

const EMPTY_BACKGROUND: ReadonlyMap<string, BackgroundCommand> = new Map();
export const BackgroundContext =
  createContext<ReadonlyMap<string, BackgroundCommand>>(EMPTY_BACKGROUND);

type DiffRow = {
  type: "add" | "remove" | "context";
  oldLine: number | null;
  newLine: number | null;
  text: string;
};

type Summary = { icon: LucideIcon; label: string; detail: string; mono?: boolean; badge?: string };

const COLOR_CODES = new RegExp(`${String.fromCharCode(27)}\\[[\\d;]*m`, "g");
const MARKERS = { add: "+", remove: "−", context: " " };
const SELF_DESCRIBING = new Set([
  "Read",
  "Grep",
  "Glob",
  "WebFetch",
  "WebSearch",
  "TodoWrite",
  "Skill",
]);
const SHORTEST_MS = 10;

function diffRows(response: ToolResponse | null, content: ToolState["content"]): DiffRow[] {
  const rows: DiffRow[] = [];
  const push = (
    type: DiffRow["type"],
    oldLine: number | null,
    newLine: number | null,
    text: string,
  ) => rows.push({ type, oldLine, newLine, text });
  const patch = response?.structuredPatch;
  if (patch && patch.length > 0) {
    for (const hunk of patch) {
      let oldLine = hunk.oldStart;
      let newLine = hunk.newStart;
      for (const line of hunk.lines) {
        const text = line.slice(1);
        if (line.startsWith("+")) push("add", null, newLine++, text);
        else if (line.startsWith("-")) push("remove", oldLine++, null, text);
        else push("context", oldLine++, newLine++, text);
      }
    }
    return rows;
  }
  for (const entry of content) {
    if (entry.type !== "diff") continue;
    let oldLine = 1;
    let newLine = 1;
    for (const part of diffLines(entry.oldText ?? "", entry.newText)) {
      for (const text of part.value.replace(/\n$/, "").split("\n")) {
        if (part.added) push("add", null, newLine++, text);
        else if (part.removed) push("remove", oldLine++, null, text);
        else push("context", oldLine++, newLine++, text);
      }
    }
  }
  return rows;
}

function diffStats(rows: DiffRow[]) {
  let added = 0;
  let removed = 0;
  for (const row of rows) {
    if (row.type === "add") added += 1;
    else if (row.type === "remove") removed += 1;
  }
  return { added, removed };
}

function ExpandMore({
  hidden,
  icon,
  onClick,
}: {
  hidden: number;
  icon?: boolean;
  onClick(): void;
}) {
  if (hidden <= 0) return null;
  return (
    <button type="button" className="more" onClick={onClick}>
      {hidden} more {hidden === 1 ? "line" : "lines"} {icon && <ChevronDown size={13} />}
    </button>
  );
}

function DiffView({ rows }: { rows: DiffRow[] }) {
  const [expanded, setExpanded] = useState(false);
  const visible = useMemo(() => (expanded ? rows : rows.slice(0, 16)), [rows, expanded]);
  return (
    <div className="card diff">
      <div className="diff-rows">
        {visible.map((row, i) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: rows are positional and never reorder
          <div key={i} className={`diff-row ${row.type}`}>
            <span className="diff-line">{row.oldLine ?? row.newLine}</span>
            <span className="diff-marker">{MARKERS[row.type]}</span>
            <span className="diff-text">{row.text || " "}</span>
          </div>
        ))}
      </div>
      <ExpandMore hidden={rows.length - visible.length} onClick={() => setExpanded(true)} />
    </div>
  );
}

function Output({ text, tone = "normal" }: { text: string; tone?: "normal" | "error" }) {
  const [expanded, setExpanded] = useState(false);
  const lines = useMemo(() => text.replace(COLOR_CODES, "").replace(/\n$/, "").split("\n"), [text]);
  const visible = useMemo(() => (expanded ? lines : lines.slice(0, 8)), [lines, expanded]);
  return (
    <div className={`card output ${tone}`}>
      <pre>{visible.join("\n")}</pre>
      <ExpandMore hidden={lines.length - visible.length} icon onClick={() => setExpanded(true)} />
    </div>
  );
}

export function toolFile({ input, locations, content }: ToolState) {
  return (
    input.file_path ??
    input.notebook_path ??
    locations[0]?.path ??
    content.find((e) => e.type === "diff")?.path
  );
}

const isCommand = (tool: ToolState) =>
  tool.toolName === "Bash" || (tool.kind === "execute" && tool.input.command !== undefined);

const isEditCall = (tool: ToolState) =>
  tool.kind === "edit" || tool.content.some((e) => e.type === "diff");

function summarize(tool: ToolState): Summary {
  const review = guardianReview(tool);
  if (review) return { icon: Shield, ...review, mono: true };
  const { input, kind, title } = tool;
  const directFile = input.file_path ?? input.notebook_path;
  switch (tool.toolName) {
    case "Read":
      return {
        icon: FileText,
        label: "Read",
        detail: directFile ? basename(directFile) : "",
        mono: true,
      };
    case "Write":
      return {
        icon: FilePlus,
        label: "Write",
        detail: directFile ? basename(directFile) : "",
        mono: true,
      };
    case "Edit":
    case "MultiEdit":
    case "NotebookEdit":
      return {
        icon: Pencil,
        label: "Edit",
        detail: directFile ? basename(directFile) : "",
        mono: true,
      };
    case "Bash":
      return {
        icon: SquareTerminal,
        label: "Bash",
        detail: input.description ?? (input.command ?? "").split("\n")[0] ?? "",
        mono: !input.description,
      };
    case "Grep":
      return { icon: Search, label: "Search", detail: `“${input.pattern ?? ""}”`, mono: true };
    case "Glob":
      return { icon: Search, label: "Find", detail: input.pattern ?? "", mono: true };
    case "WebFetch":
      return { icon: Globe, label: "Fetch", detail: input.url ?? "", mono: true };
    case "WebSearch":
      return { icon: Globe, label: "Web search", detail: input.query ?? "" };
    case "Task":
    case "Agent":
      return {
        icon: Bot,
        label: "Agent",
        detail: input.description ?? title,
        badge: input.subagent_type,
      };
    case "TodoWrite": {
      const todos = input.todos;
      const done = todos?.filter((t) => t.status === "completed").length ?? 0;
      return { icon: ListTodo, label: "Todo", detail: todos ? `${done}/${todos.length}` : "" };
    }
    case "Skill":
      return { icon: Sparkles, label: "Skill", detail: input.skill ?? title };
    default: {
      const file = toolFile(tool);
      if (isCommand(tool)) {
        return {
          icon: SquareTerminal,
          label: "Shell",
          detail: input.description ?? input.command?.split("\n")[0] ?? title,
          mono: !input.description,
        };
      }
      if (kind === "read" && file)
        return { icon: FileText, label: "Read", detail: basename(file), mono: true };
      if (kind === "edit" && file)
        return { icon: Pencil, label: "Edit", detail: basename(file), mono: true };
      if (kind === "search")
        return { icon: Search, label: "Search", detail: input.pattern ?? input.query ?? title };
      if (kind === "fetch")
        return { icon: Globe, label: "Fetch", detail: input.url ?? input.query ?? title };
      return { icon: Wrench, label: tool.toolName ?? "Tool", detail: title };
    }
  }
}

function contentText(tool: ToolState) {
  return tool.content
    .flatMap((e) => (e.type === "content" && e.content.type === "text" ? [e.content.text] : []))
    .join("\n");
}

function stripFence(text: string) {
  return /^```[a-z]*\n([\s\S]*?)\n?```\s*$/.exec(text.trim())?.[1] ?? text;
}

function bashOutput(tool: ToolState) {
  const { stdout, stderr } = tool.response ?? {};
  if (stdout !== undefined || stderr !== undefined)
    return { stdout: stdout ?? "", stderr: stderr ?? "" };
  if (tool.status === "pending" || tool.status === "in_progress") return { stdout: "", stderr: "" };
  const text = tool.output ?? stripFence(contentText(tool));
  return tool.status === "failed" ? { stdout: "", stderr: text } : { stdout: text, stderr: "" };
}

function backgroundMeta({ awaited, endedAt, startedAt }: BackgroundCommand) {
  return endedAt === null ? (
    <span className="background-state">{awaited ? "Waiting on it" : "In the background"}</span>
  ) : (
    <span>Ran in the background · {formatDuration(endedAt - startedAt)}</span>
  );
}

export function writtenPage(tool: ToolState) {
  if (tool.toolName !== "Write" || !/\.(html?|svg)$/i.test(tool.input.file_path ?? "")) return null;
  return tool.input.content ?? null;
}

function resultCount(tool: ToolState) {
  if (tool.response?.numFiles !== undefined) {
    return `${tool.response.numFiles} ${tool.response.numFiles === 1 ? "file" : "files"}`;
  }
  if (tool.response?.numLines !== undefined) {
    return `${tool.response.numLines} ${tool.response.numLines === 1 ? "line" : "lines"}`;
  }
  return null;
}

export const editStats = (tool: ToolState) =>
  diffStats(isEditCall(tool) ? diffRows(tool.response, tool.content) : []);

export const showsChildren = (tool: ToolState) =>
  !isEditCall(tool) && tool.toolName !== "Bash" && tool.children.length > 0;

export function ToolCall({
  tool,
  holdsPrompt,
  renderChildren,
}: {
  tool: ToolState;
  holdsPrompt: boolean;
  renderChildren(items: Item[]): ReactNode;
}) {
  const summary = summarize(tool);
  const Icon = summary.icon;
  const active = tool.status === "pending" || tool.status === "in_progress";
  const failed = tool.status === "failed";
  const isEdit = isEditCall(tool);
  const isBash = isCommand(tool);
  const background = useContext(BackgroundContext).get(tool.toolCallId) ?? null;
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
            onClick={(e) => {
              e.stopPropagation();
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
    if (preview && page !== null) {
      body = <HtmlPreview html={page} />;
    } else if (rows.length > 0) body = <DiffView rows={rows} />;
  } else if (isBash) {
    const command = tool.input.command ?? "";
    const { stdout, stderr } = bashOutput(tool);
    body = (
      <>
        {command && (
          <div className="card command">
            <pre>
              {Array.from(command.matchAll(/\S+|\s+/g), (m) =>
                /\s/.test(m[0]) ? m[0] : <span key={m.index}>{m[0]}</span>,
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
    const output = tool.output ?? stripFence(contentText(tool));
    const described = tool.toolName !== null && SELF_DESCRIBING.has(tool.toolName);
    const input =
      described || tool.rawInput === undefined ? "" : JSON.stringify(tool.rawInput, null, 2);
    const showInput = input !== "" && input !== "{}";
    if (output || showInput) {
      body = (
        <>
          {showInput && <Output text={input} />}
          {output && <Output text={output} tone={failed ? "error" : "normal"} />}
        </>
      );
    }
  }

  return (
    <div className={`tool ${failed ? "failed" : ""}`}>
      <button
        type="button"
        className="tool-row"
        disabled={body === null}
        onClick={() => setOpen(!expanded)}
      >
        <span className={`tool-icon ${active || background?.endedAt === null ? "active" : ""}`}>
          <Icon size={15} />
        </span>
        <span className="tool-label">{summary.label}</span>
        {summary.badge && <span className="badge">{summary.badge}</span>}
        <span className={`tool-detail ${summary.mono ? "mono" : ""}`}>{summary.detail}</span>
        {body !== null && (
          <ChevronRight size={13} className={`chevron ${expanded ? "open" : ""}`} />
        )}
        <span className="tool-meta">{meta}</span>
      </button>
      {expanded && body}
    </div>
  );
}
