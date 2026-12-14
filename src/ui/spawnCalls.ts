import { z } from "zod";
import type { ToolState } from "./store";

const SPAWN_NAME = /claudesaurus(?:__|: |_|\.|\/)spawn_subagent$/;
const MESSAGE_NAME = /claudesaurus(?:__|: |_|\.|\/)message_subagent$/;
const SPAWNED_ID = /Started subagent (block:[\w-]+)/;

const McpArgs = z.object({
  agent: z.string().optional(),
  title: z.string().optional(),
  id: z.string().optional(),
  text: z.string().optional(),
});
const McpCallWrapperSchema = z
  .object({
    ServerName: z.string().optional(),
    serverName: z.string().optional(),
    ToolName: z.string().optional(),
    toolName: z.string().optional(),
    Arguments: McpArgs.optional(),
    arguments: McpArgs.optional(),
  })
  .catch({});
export const McpInputSchema = z
  .union([
    z.object({ Arguments: McpArgs }).transform((i) => i.Arguments),
    z.object({ arguments: McpArgs }).transform((i) => i.arguments),
    McpArgs,
  ])
  .catch({});

function isClaudesaurusCall(tool: ToolState, pattern: RegExp, toolName: string) {
  if (pattern.test(tool.toolName ?? "") || pattern.test(tool.title)) return true;
  if (
    !(tool.rawInput instanceof Object) ||
    (!("ServerName" in tool.rawInput) && !("serverName" in tool.rawInput))
  ) {
    return false;
  }
  const wrapped = McpCallWrapperSchema.parse(tool.rawInput);
  return (
    (wrapped.ServerName ?? wrapped.serverName) === "claudesaurus" &&
    (wrapped.ToolName ?? wrapped.toolName) === toolName
  );
}

export const isSpawnCall = (tool: ToolState) =>
  isClaudesaurusCall(tool, SPAWN_NAME, "spawn_subagent");
export const isMessageCall = (tool: ToolState) =>
  isClaudesaurusCall(tool, MESSAGE_NAME, "message_subagent");

export function toolText(tool: ToolState) {
  return [
    tool.output ?? "",
    ...tool.content.flatMap((e) =>
      e.type === "content" && e.content.type === "text" ? [e.content.text] : [],
    ),
  ].join("\n");
}

export const spawnedId = (tool: ToolState) => SPAWNED_ID.exec(toolText(tool))?.[1] ?? null;
