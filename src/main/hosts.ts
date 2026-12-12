import { spawn } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { z } from "zod";
import { compareVersions } from "../../bin/runtime.mjs";
import type { HostCheck } from "./hostCheck";
import { ErrorMessageSchema } from "./util";

export const REX_API_FOR_SUBAGENTS = 28;
export const FIRST_REMOTE_VERSION = "0.14.1";
const INSTALL_TIMEOUT_MS = 10 * 60_000;
const CHECK_TIMEOUT_MS = 10 * 60_000;
const RESTART_WAIT_MS = 90_000;
const RESTART_POLL_MS = 2000;

export const requiredVersion = (own: string) =>
  compareVersions(own, FIRST_REMOTE_VERSION) >= 0 ? own : FIRST_REMOTE_VERSION;

export function releaseChannel(rexVersion: string) {
  if (/snapshot|alpha/.test(rexVersion)) return "snapshot";
  if (/preview|beta|rc/.test(rexVersion)) return "preview";
  return "stable";
}

export function sshTarget(endpoint: string) {
  if (endpoint.startsWith("ssh://")) return endpoint;
  try {
    const { protocol, hostname } = new URL(endpoint);
    return protocol.startsWith("http") && hostname ? `ssh://${hostname}` : null;
  } catch {
    return null;
  }
}

const StatusSchema = z.object({ api_revision: z.number() });
const HostsSchema = z.object({
  hosts: z.array(
    z.object({ host: z.object({ label: z.string(), endpoints: z.array(z.string()) }) }),
  ),
});
const HostCheckSchema: z.ZodType<HostCheck> = z.union([
  z.object({ ok: z.literal(true), version: z.string(), updated: z.boolean() }),
  z.object({ ok: z.literal(false), reason: z.string() }),
]);

function run(command: string, args: string[], timeout = 30_000) {
  return new Promise<{ stdout: string }>((resolve, reject) => {
    const child = spawn(command, args, { detached: true, stdio: ["ignore", "pipe", "pipe"] });
    let stdout = "";
    let stderr = "";
    child.stdout.setEncoding("utf8").on("data", (chunk: string) => {
      stdout += chunk;
    });
    child.stderr.setEncoding("utf8").on("data", (chunk: string) => {
      stderr += chunk;
    });
    const timer = setTimeout(() => {
      if (child.pid) process.kill(-child.pid, "SIGTERM");
      stderr ||= `${command} ${args.slice(0, 4).join(" ")} took too long`;
    }, timeout);
    child.on("error", reject);
    child.on("close", (code) => {
      clearTimeout(timer);
      if (code === 0) resolve({ stdout });
      else reject({ stderr: stderr || `${command} exited with status ${code}` });
    });
  });
}

const rex = (args: string[], timeout?: number) => run("rex", args, timeout);

const RESTART_SCRIPT = `sh -c 'PATH="$HOME/.local/bin:$PATH"; rex server stop; rex ls >/dev/null 2>&1; true'`;

export function sshArgs(target: string) {
  const { username, hostname, port } = new URL(target);
  return [
    "-o",
    "BatchMode=yes",
    ...(port ? ["-p", port] : []),
    username ? `${username}@${hostname}` : hostname,
  ];
}

const FailureSchema = z.union([
  z.object({ stderr: z.string().min(1) }).transform(({ stderr }) => {
    const errors = stderr.match(/^Error: .*$/gm);
    return (errors?.at(-1) ?? stderr).replace(/^Error: /, "").trim();
  }),
  ErrorMessageSchema,
]);

async function apiRevision(host: string) {
  const { stdout } = await rex(["-S", host, "server", "status", "--json"]);
  return StatusSchema.parse(JSON.parse(stdout)).api_revision;
}

async function endpointOf(host: string) {
  if (host.includes("://")) return host;
  const { stdout } = await rex(["hosts", "--json"]);
  return (
    HostsSchema.parse(JSON.parse(stdout)).hosts.find((h) => h.host.label === host)?.host
      .endpoints[0] ?? null
  );
}

async function updateRex(host: string, api: number) {
  const endpoint = await endpointOf(host);
  const target = endpoint ? sshTarget(endpoint) : null;
  const tooOld = `Rex on ${host} is too old for subagents (API revision ${api}; they need ${REX_API_FOR_SUBAGENTS})`;
  if (!target) throw new Error(`${tooOld}, and Claudesaurus has no ssh address to update it.`);
  const local = (await rex(["version"])).stdout.split("\n")[0] ?? "";
  const install = (extra: string[]) =>
    rex(
      ["server", "install", target, "--channel", releaseChannel(local), "--yes", ...extra],
      INSTALL_TIMEOUT_MS,
    );
  try {
    try {
      await install([]);
    } catch (error) {
      if (!FailureSchema.parse(error).includes("already has the Rex package")) throw error;
      await install(["--package"]);
    }
  } catch (error) {
    throw new Error(
      `${tooOld}, and updating it over ${target} failed: ${FailureSchema.parse(error)}`,
    );
  }
  const installed = await apiRevision(host).catch(() => null);
  if (installed === null || installed < REX_API_FOR_SUBAGENTS) {
    try {
      await run("ssh", [...sshArgs(target), RESTART_SCRIPT], INSTALL_TIMEOUT_MS);
    } catch (error) {
      throw new Error(
        `${tooOld}. Claudesaurus updated it over ${target}, but restarting it there failed: ${FailureSchema.parse(error)}`,
      );
    }
  }
  const giveUp = Date.now() + RESTART_WAIT_MS;
  for (;;) {
    const now = await apiRevision(host).catch(() => null);
    if (now !== null && now >= REX_API_FOR_SUBAGENTS) return;
    if (Date.now() > giveUp) {
      throw new Error(
        `${tooOld}. Claudesaurus updated it over ${target}, but the server there ${now === null ? "did not come back" : `still speaks revision ${now}`}.`,
      );
    }
    await new Promise((resolve) => setTimeout(resolve, RESTART_POLL_MS));
  }
}

async function checkClaudesaurus(host: string, session: string, required: string, script: string) {
  const local = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-check-"));
  const remote = `/tmp/${path.basename(local)}`;
  try {
    fs.copyFileSync(script, path.join(local, "host-check.cjs"));
    await rex(["-S", host, "cp", "-r", local, `:${remote}`]);
    const check = `${remote}/host-check.cjs`;
    const result = `${remote}/result.json`;
    await rex(
      [
        "-S",
        host,
        "run",
        "-s",
        session,
        "--focus=false",
        "--wait",
        "--label",
        "Updating Claudesaurus",
        "--",
        "node",
        check,
        required,
        result,
      ],
      CHECK_TIMEOUT_MS,
    );
    await rex(["-S", host, "cp", `:${remote}/result.json`, `${local}/`]);
    return HostCheckSchema.parse(
      JSON.parse(fs.readFileSync(path.join(local, "result.json"), "utf8")),
    );
  } catch (error) {
    throw new Error(
      `Claudesaurus could not check its version on ${host}: ${FailureSchema.parse(error)}`,
    );
  } finally {
    fs.rmSync(local, { recursive: true, force: true });
  }
}

export function createHostPreparer(options: { ownVersion: string; checkScript: string }) {
  const rexReady = new Map<string, Promise<string | null>>();
  const appReady = new Map<string, Promise<string | null>>();

  function once(
    done: Map<string, Promise<string | null>>,
    host: string,
    work: () => Promise<string | null>,
  ) {
    const known = done.get(host);
    if (known) return known;
    const started = work();
    done.set(host, started);
    started.catch(() => {
      if (done.get(host) === started) done.delete(host);
    });
    return started;
  }

  return {
    rex: (host: string) =>
      once(rexReady, host, async () => {
        let api: number;
        try {
          api = await apiRevision(host);
        } catch (error) {
          throw new Error(`Rex cannot reach ${host}: ${FailureSchema.parse(error)}`);
        }
        if (api >= REX_API_FOR_SUBAGENTS) return null;
        await updateRex(host, api);
        return `Rex on ${host} was too old for subagents, so Claudesaurus updated it, which restarted it there.`;
      }),
    claudesaurus: (host: string, session: string) =>
      once(appReady, host, async () => {
        const required = requiredVersion(options.ownVersion);
        const check = await checkClaudesaurus(host, session, required, options.checkScript);
        if (!check.ok) {
          throw new Error(`Claudesaurus on ${host} must be ${required} or newer: ${check.reason}.`);
        }
        return check.updated ? `Claudesaurus on ${host} was updated to ${check.version}.` : null;
      }),
    forget(host: string) {
      rexReady.delete(host);
      appReady.delete(host);
    },
  };
}
