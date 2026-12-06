import { isMessageCall, isSpawnCall } from "./components/Subagents";
import { toolFile, writtenPage } from "./components/ToolCall";
import type { Item, ToolState } from "./store";

export type Run = [Item, ...Item[]];

function folds(item: Item, background: ReadonlySet<string>) {
  if (item.kind === "thought") return true;
  if (item.kind !== "tool") return false;
  const { tool } = item;
  return (
    !isSpawnCall(tool) &&
    !isMessageCall(tool) &&
    !background.has(tool.toolCallId) &&
    writtenPage(tool) === null
  );
}

export function foldRuns(items: Item[], background: ReadonlySet<string>) {
  const runs: Run[] = [];
  for (const item of items) {
    const last = runs.at(-1);
    if (last && folds(item, background) && folds(last[0], background)) last.push(item);
    else runs.push([item]);
  }
  return runs;
}

function workKind(tool: ToolState) {
  return tool.children.length > 0 ? "agent" : tool.kind;
}

function describe(kind: ReturnType<typeof workKind>, count: number) {
  const counted = (noun: string) => `${count} ${noun}${count === 1 ? "" : "s"}`;
  switch (kind) {
    case "read":
      return `read ${counted("file")}`;
    case "edit":
      return `edited ${counted("file")}`;
    case "delete":
      return `deleted ${counted("file")}`;
    case "move":
      return `moved ${counted("file")}`;
    case "search":
      return "searched";
    case "execute":
      return `ran ${counted("command")}`;
    case "fetch":
      return `fetched ${counted("page")}`;
    case "agent":
      return `ran ${counted("agent")}`;
    default:
      return `used ${counted("tool")}`;
  }
}

const FILE_KINDS = new Set(["read", "edit", "delete", "move"]);

export function runSummary(tools: ToolState[]) {
  const work = new Map<string, { kind: ReturnType<typeof workKind>; targets: Set<string> }>();
  for (const tool of tools) {
    const kind = workKind(tool);
    const file = toolFile(tool);
    const target = FILE_KINDS.has(kind) && file ? file : tool.toolCallId;
    const phrase = describe(kind, 1);
    const entry = work.get(phrase) ?? { kind, targets: new Set() };
    entry.targets.add(target);
    work.set(phrase, entry);
  }
  const text = [...work.values()]
    .map(({ kind, targets }) => describe(kind, targets.size))
    .join(", ");
  return text ? text.charAt(0).toUpperCase() + text.slice(1) : "Thought";
}
