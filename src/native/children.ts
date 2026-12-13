import { randomBytes } from "node:crypto";
import { z } from "zod";

type Child = { block: string; host: string | null; token: string };
let report: ((child: Child) => void) | null = null;
const waiting: Child[] = [];
export function watchChildren(callback: ((child: Child) => void) | null) {
  report = callback;
  if (callback) for (const item of waiting.splice(0)) callback(item);
}
export function preparePane(args: string[], host: string | null) {
  const parsed = z
    .array(z.string())
    .optional()
    .parse(JSON.parse(process.env.NATIVE_BOOT ?? "null") ?? undefined);
  if (!parsed) return { command: args, started: () => {} };
  const token = randomBytes(12).toString("hex");
  const modules = host ? "" : (process.env.NODE_PATH ?? "");
  return {
    command: [...parsed, host ? "node" : process.execPath, modules, token, ...args],
    started(block: string) {
      const item = { token, block, host };
      if (report) report(item);
      else waiting.push(item);
    },
  };
}
