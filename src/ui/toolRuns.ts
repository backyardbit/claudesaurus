import { isMessageCall, isSpawnCall } from "./components/Subagents";
import { writtenPage } from "./components/ToolCall";
import type { Item } from "./store";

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
