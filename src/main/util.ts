import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { z } from "zod";

export const ErrorMessageSchema = z.union([
  z.object({ message: z.string() }).transform(({ message }) => message),
  z.unknown().transform(String),
]);

export function statePath(parts: string[], env: NodeJS.ProcessEnv = process.env) {
  const base = env.XDG_STATE_HOME || path.join(os.homedir(), ".local", "state");
  return path.join(base, "claudesaurus", ...parts);
}

export function cacheHome() {
  return path.join(process.env.XDG_CACHE_HOME ?? path.join(os.homedir(), ".cache"), "claudesaurus");
}

export function writeAtomic(file: string, content: string, mode?: number) {
  const dir = path.dirname(file);
  const dirMode = mode === undefined ? undefined : 0o700;
  fs.mkdirSync(dir, { recursive: true, mode: dirMode });
  if (dirMode !== undefined) {
    try {
      fs.chmodSync(dir, dirMode);
    } catch {}
  }
  const temporary = `${file}.${process.pid}.tmp`;
  fs.writeFileSync(temporary, content, mode === undefined ? undefined : { mode });
  fs.renameSync(temporary, file);
}

export function clip(text: string, max: number) {
  return text.length > max ? `${text.slice(0, max - 1)}…` : text;
}

export function besideNode(nodePath: string, program: string) {
  const beside = path.join(path.dirname(nodePath), program);
  return path.isAbsolute(nodePath) && fs.existsSync(beside) ? beside : program;
}

export function writeToTerminal(sequence: string) {
  try {
    fs.writeSync(process.stdout.fd, sequence);
  } catch {}
}
