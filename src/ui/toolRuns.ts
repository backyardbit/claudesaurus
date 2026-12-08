import { isMessageCall, isSpawnCall } from "./components/Subagents";
import { writtenPage } from "./components/ToolCall";
import type { Item } from "./store";

export type Run = [Item, ...Item[]];

const folds = (item: Item, background: ReadonlySet<string>) =>
  item.kind === "thought" ||
  (item.kind === "tool" &&
    !isSpawnCall(item.tool) &&
    !isMessageCall(item.tool) &&
    !background.has(item.tool.toolCallId) &&
    writtenPage(item.tool) === null);

export function foldRuns(items: Item[], background: ReadonlySet<string>) {
  const runs: Run[] = [];
  for (const item of items) {
    const last = runs.at(-1);
    if (last && folds(item, background) && folds(last[0], background)) last.push(item);
    else runs.push([item]);
  }
  return runs;
}
