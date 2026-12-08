import { createHash, randomUUID } from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { z } from "zod";
import { statePath, writeAtomic } from "./util";

export const OSC7577_TOKEN_ENV = "OSC7577_TOKEN";
export const MAX_RESUME_BYTES = 2048;
export const MAX_RESUME_ARGV = 64;
export const RESUME_FILE_MAX_AGE_MS = 30 * 24 * 60 * 60 * 1000;

const CONTROL_CHAR = /\p{Cc}/u;

export type ResumeState =
  | {
      version: 1;
      kind: "chat";
      agentId: string;
      sessionId: string | null;
      model?: string;
      effort?: string;
      mode?: string;
    }
  | { version: 1; kind: "pr"; target: string };

const isPositiveInt = (value: number) => Number.isSafeInteger(value) && value > 0;

function isValidProgram(program: string) {
  if (!program || CONTROL_CHAR.test(program)) return false;
  if (path.isAbsolute(program)) return true;
  return !program.startsWith("-") && !program.includes("/") && !program.includes("\\");
}

function signSequence(pid: number, time: number, pairs: string[], token: string) {
  if (!token || !isPositiveInt(pid) || !isPositiveInt(time)) return null;
  const body = [`pid=${pid}`, `time=${time}`, ...pairs].join(":");
  const mac = createHash("sha256").update(`${body}:${token}`, "utf8").digest("hex");
  const sequence = `\x1b]7577;${body}:mac=${mac}\x1b\\`;
  return Buffer.byteLength(sequence, "utf8") <= MAX_RESUME_BYTES ? sequence : null;
}

const b64 = (text: string) => Buffer.from(text, "utf8").toString("base64");

export function encodeResume({
  pid,
  time,
  argv,
  cwd,
  token,
}: {
  pid: number;
  time: number;
  argv: readonly string[];
  cwd?: string;
  token: string;
}): string | null {
  const program = argv[0];
  if (argv.length === 0 || argv.length > MAX_RESUME_ARGV || !program || !isValidProgram(program)) {
    return null;
  }
  if (argv.some((arg) => CONTROL_CHAR.test(arg))) return null;
  if (cwd !== undefined && (!path.isAbsolute(cwd) || CONTROL_CHAR.test(cwd))) return null;
  const pairs = [`argv=${argv.map(b64).join(",")}`];
  if (cwd !== undefined) pairs.push(`cwd=${b64(cwd)}`);
  return signSequence(pid, time, pairs, token);
}

export function encodeClearResume({
  pid,
  time,
  token,
}: {
  pid: number;
  time: number;
  token: string;
}) {
  return signSequence(pid, time, ["clear=1"], token);
}

export function takeResumeToken(env: NodeJS.ProcessEnv = process.env): string | null {
  const token = env[OSC7577_TOKEN_ENV];
  delete env[OSC7577_TOKEN_ENV];
  return token || null;
}

export function ownerPid(env: NodeJS.ProcessEnv = process.env): number {
  const raw = env.CLAUDESAURUS_OWNER_PID;
  const parsed = raw && /^[1-9][0-9]*$/.test(raw) ? Number(raw) : 0;
  return isPositiveInt(parsed) ? parsed : process.pid;
}

const CommandSchema = z.array(z.string().min(1)).min(1);

export function resumeCommand(env: NodeJS.ProcessEnv = process.env): string[] | null {
  const raw = env.CLAUDESAURUS_COMMAND;
  if (!raw) return null;
  try {
    const parsed = CommandSchema.safeParse(JSON.parse(raw));
    const program = parsed.success ? parsed.data[0] : undefined;
    return parsed.success && program && isValidProgram(program) ? parsed.data : null;
  } catch {
    return null;
  }
}

export function pruneResumeFiles(
  dir: string,
  nowMs = Date.now(),
  maxAgeMs = RESUME_FILE_MAX_AGE_MS,
) {
  let entries: string[];
  try {
    entries = fs.readdirSync(dir);
  } catch {
    return;
  }
  for (const name of entries) {
    if (!name.endsWith(".json")) continue;
    const entry = path.join(dir, name);
    try {
      const stat = fs.statSync(entry);
      if (stat.isFile() && nowMs - stat.mtimeMs > maxAgeMs) fs.rmSync(entry, { force: true });
    } catch {}
  }
}

export function createResumeReporter(options: {
  write: (sequence: string) => void;
  token: string | null;
  pid: number;
  command: readonly string[] | null;
  cwd: string;
  dir?: string;
  id?: string;
  now?: () => number;
}) {
  const { write, token, pid, command, cwd } = options;
  if (!token || !command || command.length === 0) {
    return { update(_state: ResumeState) {}, rereport() {}, clear() {} };
  }
  const activeToken = token;
  const activeCommand = command;
  const dir = options.dir ?? statePath(["resume"]);
  const file = path.join(dir, `${options.id ?? randomUUID()}.json`);
  const now = options.now ?? Date.now;
  let pruned = false;
  let reported = false;
  let lastJson: string | null = null;
  let lastTime = 0;

  const timestamp = () => {
    lastTime = Math.max(lastTime, Math.floor(now() / 1000));
    return lastTime;
  };

  function clear() {
    try {
      fs.rmSync(file, { force: true });
    } catch {}
    if (!reported) return;
    reported = false;
    lastJson = null;
    const sequence = encodeClearResume({ pid, time: timestamp(), token: activeToken });
    if (sequence) write(sequence);
  }

  function sendCurrent() {
    const sequence = encodeResume({
      pid,
      time: timestamp(),
      argv: [...activeCommand, "--resume-file", file],
      cwd,
      token: activeToken,
    });
    if (!sequence) {
      clear();
      return;
    }
    reported = true;
    write(sequence);
  }

  return {
    update(state: ResumeState) {
      const json = JSON.stringify(state);
      if (json === lastJson && reported) return;
      if (!pruned) {
        pruned = true;
        pruneResumeFiles(dir, now());
      }
      try {
        writeAtomic(file, `${json}\n`, 0o600);
      } catch {
        clear();
        return;
      }
      lastJson = json;
      sendCurrent();
    },
    rereport() {
      if (reported) sendCurrent();
    },
    clear,
  };
}
