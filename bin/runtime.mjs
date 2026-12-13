import { spawnSync } from "node:child_process";
import fs from "node:fs";
import { createRequire } from "node:module";
import os from "node:os";
import path from "node:path";

export const PNPM = "pnpm@9.15.4";

const APP_FILES = ["package.json", "pnpm-lock.yaml", "patches", "bin", "dist", "rex"];
const STALE_SETUP_MS = 60 * 60 * 1000;
const SEMVER_RE = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/;
const KEEP_VERSIONS = 2;

export function runtimeHome() {
  const data = process.env.XDG_DATA_HOME ?? path.join(os.homedir(), ".local", "share");
  return path.join(data, "claudesaurus");
}

export function isSemver(value) {
  return SEMVER_RE.test(value);
}

function compareNumerals(a, b) {
  if (a.length !== b.length) return a.length - b.length;
  return a < b ? -1 : a > b ? 1 : 0;
}

export function compareVersions(a, b) {
  const left = SEMVER_RE.exec(a);
  const right = SEMVER_RE.exec(b);
  if (!left || !right) return 0;
  for (let i = 1; i <= 3; i += 1) {
    const diff = compareNumerals(left[i] ?? "", right[i] ?? "");
    if (diff !== 0) return diff;
  }
  return 0;
}

export function isInsideDir(target, parent) {
  const relative = path.relative(path.resolve(parent), path.resolve(target));
  return relative !== "" && !relative.startsWith("..") && !path.isAbsolute(relative);
}

export function electronIntact(root) {
  try {
    const pixel = path.dirname(
      createRequire(path.join(root, "package.json")).resolve("@zenbu-labs/pixel/package.json"),
    );
    if (process.platform === "linux") return fs.existsSync(path.join(pixel, "electron/dist/pixel"));
    const framework = path.join(
      pixel,
      "electron/dist/Electron.app/Contents/Frameworks/Electron Framework.framework",
    );
    return fs.lstatSync(path.join(framework, "Electron Framework")).isSymbolicLink();
  } catch {
    return false;
  }
}

export function isRuntimeReady(root, checkElectron = electronIntact) {
  return (
    fs.existsSync(path.join(root, "package.json")) &&
    fs.existsSync(path.join(root, "dist", "main.cjs")) &&
    checkElectron(root)
  );
}

export function latestInstalledVersion(home, afterVersion, checkElectron = electronIntact) {
  if (!fs.existsSync(home)) return null;
  let best = null;
  for (const name of fs.readdirSync(home)) {
    if (!SEMVER_RE.test(name)) continue;
    if (afterVersion && compareVersions(name, afterVersion) <= 0) continue;
    if (best && compareVersions(name, best.version) <= 0) continue;
    const root = path.join(home, name);
    if (isRuntimeReady(root, checkElectron)) best = { version: name, root };
  }
  return best;
}

export function pruneOldVersions(home, version, now = Date.now(), staleMs = STALE_SETUP_MS) {
  try {
    const entries = fs.readdirSync(home);
    const installed = entries
      .filter((name) => SEMVER_RE.test(name))
      .toSorted((left, right) => compareVersions(right, left));
    const keep = new Set([version, ...installed.slice(0, KEEP_VERSIONS)]);
    for (const name of entries) {
      if (keep.has(name)) continue;
      const entry = path.join(home, name);
      const unfinished = name.includes(".setup-") || name.endsWith(".lock");
      if (unfinished && now - fs.statSync(entry).mtimeMs < staleMs) continue;
      fs.rmSync(entry, { recursive: true, force: true });
    }
  } catch {}
}

export function restartArgs(previousArgs, request) {
  const stripWithValue = new Set([
    "--resume",
    "--agent",
    ...(request.sessionId ? ["--model", "--effort", "--mode"] : []),
  ]);
  const kept = [];
  for (let i = 0; i < previousArgs.length; i += 1) {
    const arg = previousArgs[i];
    if (arg === "--continue") continue;
    if (stripWithValue.has(arg)) {
      i += 1;
      continue;
    }
    const eq = arg.indexOf("=");
    if (eq !== -1 && stripWithValue.has(arg.slice(0, eq))) continue;
    kept.push(arg);
  }
  if (request.agentId) kept.push("--agent", request.agentId);
  if (request.sessionId) kept.push("--resume", request.sessionId);
  return kept;
}

export function envWithoutResumeToken(env = process.env) {
  const { OSC7577_TOKEN: _unused, ...clean } = env;
  return clean;
}

const nonEmpty = (value) => String(value ?? "").length > 0 && value === String(value);

export function resolveResumeFileArgs(args) {
  let file = null;
  const remaining = [];
  for (let i = 0; i < args.length; i += 1) {
    const arg = args[i];
    if (arg === "--resume-file") {
      file = args[++i] ?? null;
    } else if (arg.startsWith("--resume-file=")) {
      file = arg.slice("--resume-file=".length);
    } else {
      remaining.push(arg);
    }
  }
  if (!file) return args;

  let parsed = null;
  try {
    parsed = JSON.parse(fs.readFileSync(file, "utf8"));
    const now = new Date();
    fs.utimesSync(file, now, now);
  } catch {
    return remaining;
  }
  if (parsed?.version !== 1) return remaining;
  if (parsed.kind === "pr" && nonEmpty(parsed.target)) {
    return ["pr", parsed.target, ...remaining];
  }
  if (parsed.kind === "chat" && nonEmpty(parsed.agentId)) {
    const resolved = ["--agent", parsed.agentId];
    if (nonEmpty(parsed.sessionId)) {
      resolved.push("--resume", parsed.sessionId);
    } else {
      for (const key of ["model", "effort", "mode"]) {
        if (nonEmpty(parsed[key])) resolved.push(`--${key}`, parsed[key]);
      }
    }
    return [...resolved, ...remaining];
  }
  return remaining;
}

export function prepareRuntime(appRoot, version) {
  const home = runtimeHome();
  const ready = path.join(home, version);
  const existing = fs.existsSync(ready);
  if (existing && electronIntact(ready)) return ready;

  console.error(
    existing
      ? `The Claudesaurus ${version} runtime in ${home} has a damaged copy of Electron. Setting it up again, which takes about a minute.`
      : `Setting up Claudesaurus ${version} for first use. This downloads its runtime into ${home} and takes about a minute.`,
  );
  const staging = `${ready}.setup-${process.pid}`;
  fs.rmSync(staging, { recursive: true, force: true });
  fs.mkdirSync(staging, { recursive: true });
  for (const name of APP_FILES) {
    const source = path.join(appRoot, name);
    if (fs.existsSync(source)) fs.cpSync(source, path.join(staging, name), { recursive: true });
  }

  const temporary = path.join(staging, ".tmp");
  fs.mkdirSync(temporary);
  const nodeFolder = path.dirname(process.execPath);
  const npx = path.join(nodeFolder, "npx");
  const installed = spawnSync(
    fs.existsSync(npx) ? npx : "npx",
    [
      "--yes",
      `--package=${PNPM}`,
      "pnpm",
      "install",
      "--prod",
      "--frozen-lockfile",
      "--config.side-effects-cache=false",
    ],
    {
      cwd: staging,
      stdio: ["ignore", "inherit", "inherit"],
      env: {
        ...envWithoutResumeToken(process.env),
        TMPDIR: temporary,
        PATH: `${nodeFolder}${path.delimiter}${process.env.PATH ?? ""}`,
      },
    },
  );
  if (installed.status !== 0 || !electronIntact(staging)) {
    fs.rmSync(staging, { recursive: true, force: true });
    const reason =
      installed.status !== 0
        ? `(${installed.error?.message ?? `pnpm exited with status ${installed.status}`}). Check the network and run it again.`
        : ": PixelGUI runtime is incomplete. Run claudesaurus --setup again.";
    console.error(`claudesaurus: setup failed${reason.startsWith(":") ? "" : " "}${reason}`);
    process.exit(1);
  }
  fs.rmSync(temporary, { recursive: true, force: true });

  if (existing) {
    try {
      fs.renameSync(ready, `${ready}.damaged-${process.pid}`);
    } catch {}
  }
  try {
    fs.renameSync(staging, ready);
  } catch (error) {
    fs.rmSync(staging, { recursive: true, force: true });
    if (!fs.existsSync(ready)) throw error;
  }
  pruneOldVersions(home, version);
  return ready;
}
