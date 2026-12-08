import { spawn } from "node:child_process";
import type { z } from "zod";

const DEFAULT_MAX_BYTES = 32 * 1024 * 1024;
const DEFAULT_TIMEOUT_MS = 60_000;
const STDERR_LIMIT = 64 * 1024;
const MESSAGE_LIMIT = 300;

type GraphQlValue =
  | string
  | number
  | boolean
  | null
  | GraphQlValue[]
  | { [name: string]: GraphQlValue };

export type GraphQlVariables = { [name: string]: GraphQlValue };

const AUTH_HINTS = [
  "gh auth login",
  "not logged in",
  "authentication failed",
  "bad credentials",
  "http 401",
];

export function ghFailureMessage(stderr: string, exitCode: number | null) {
  const lower = stderr.toLowerCase();
  if (AUTH_HINTS.some((hint) => lower.includes(hint))) {
    return "The GitHub CLI is not signed in. Run `gh auth login` in a terminal, then try again.";
  }
  if (lower.includes("rate limit")) {
    return "GitHub's API rate limit is used up. Try again later; `gh api rate_limit` says when it resets.";
  }
  const text = stderr
    .split("\n")
    .map((line) => line.replace(/^gh:\s*/, "").trim())
    .filter(Boolean)
    .join(" ");
  if (!text) return `The GitHub CLI failed (exit code ${exitCode ?? "unknown"}).`;
  return `GitHub: ${text.length > MESSAGE_LIMIT ? `${text.slice(0, MESSAGE_LIMIT - 1)}…` : text}`;
}

export function runGh(
  args: string[],
  options: { cwd: string; stdin?: string; maxBytes?: number; timeoutMs?: number },
) {
  const maxBytes = options.maxBytes ?? DEFAULT_MAX_BYTES;
  return new Promise<{ stdout: Buffer; truncated: boolean }>((resolve, reject) => {
    const child = spawn("gh", args, {
      cwd: options.cwd,
      env: {
        ...process.env,
        GH_PROMPT_DISABLED: "1",
        GH_NO_UPDATE_NOTIFIER: "1",
        GH_SPINNER_DISABLED: "1",
        NO_COLOR: "1",
      },
    });
    const chunks: Buffer[] = [];
    let size = 0;
    let truncated = false;
    let timedOut = false;
    let stderr = "";
    const timer = setTimeout(() => {
      timedOut = true;
      child.kill();
    }, options.timeoutMs ?? DEFAULT_TIMEOUT_MS);

    child.stdout.on("data", (chunk: Buffer) => {
      if (truncated) return;
      if (size + chunk.length > maxBytes) {
        chunks.push(chunk.subarray(0, maxBytes - size));
        truncated = true;
        child.kill();
        return;
      }
      chunks.push(chunk);
      size += chunk.length;
    });
    child.stderr.on("data", (chunk: Buffer) => {
      if (stderr.length < STDERR_LIMIT) stderr += chunk.toString("utf8");
    });
    child.on("error", (error) => {
      clearTimeout(timer);
      reject(
        new Error(
          "code" in error && error.code === "ENOENT"
            ? "The GitHub CLI (gh) is not installed or not on PATH. Install it from https://cli.github.com, then run `gh auth login`."
            : `Could not run the GitHub CLI: ${error.message}`,
        ),
      );
    });
    child.on("close", (code) => {
      clearTimeout(timer);
      if (timedOut) reject(new Error("The GitHub CLI took too long to answer. Try again."));
      else if (truncated) resolve({ stdout: Buffer.concat(chunks), truncated: true });
      else if (code !== 0) reject(new Error(ghFailureMessage(stderr, code)));
      else resolve({ stdout: Buffer.concat(chunks), truncated: false });
    });
    child.stdin.on("error", () => {});
    child.stdin.end(options.stdin ?? "");
  });
}

export function decodeJson<S extends z.ZodType>(schema: S, text: string, what: string) {
  let result: z.ZodSafeParseResult<z.output<S>>;
  try {
    result = schema.safeParse(JSON.parse(text));
  } catch {
    throw new Error(`GitHub sent ${what} that is not JSON.`);
  }
  if (!result.success) {
    const issue = result.error.issues[0];
    const where = issue ? ` (${issue.path.join(".")}: ${issue.message})` : "";
    throw new Error(`GitHub sent ${what} in a form Claudesaurus cannot read${where}.`);
  }
  return result.data;
}

export async function ghJson<S extends z.ZodType>(
  cwd: string,
  args: string[],
  schema: S,
  what: string,
  stdin?: string,
) {
  const output = await runGh(args, stdin === undefined ? { cwd } : { cwd, stdin });
  if (output.truncated) throw new Error(`GitHub sent too much ${what} to read.`);
  return decodeJson(schema, output.stdout.toString("utf8"), what);
}

export function graphql<S extends z.ZodType>(
  cwd: string,
  query: string,
  variables: GraphQlVariables,
  schema: S,
  what: string,
) {
  return ghJson(
    cwd,
    ["api", "graphql", "--input", "-"],
    schema,
    what,
    JSON.stringify({ query, variables }),
  );
}

export async function graphqlWrite(cwd: string, query: string, variables: GraphQlVariables) {
  await runGh(["api", "graphql", "--input", "-"], {
    cwd,
    stdin: JSON.stringify({ query, variables }),
  });
}
