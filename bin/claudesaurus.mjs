#!/usr/bin/env node
import { spawn, spawnSync } from "node:child_process";
import { once } from "node:events";
import { existsSync, readFileSync, rmSync } from "node:fs";
import { createRequire } from "node:module";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { installRexActions, removeRexActions } from "./rex-actions.mjs";
import {
  isInsideDir,
  isRuntimeReady,
  latestInstalledVersion,
  prepareRuntime,
  resolveResumeFileArgs,
  restartArgs,
  runtimeHome,
} from "./runtime.mjs";

const USAGE = `usage: claudesaurus [options]
       claudesaurus pr [PR]
       claudesaurus projects

Opens a graphical Claude Code chat in this terminal pane, working in the current directory.
The terminal must draw images with the Kitty graphics protocol, as Rex, Ghostty and kitty do.

\`claudesaurus pr\` opens a GitHub pull request to read and review instead: PR is a number of
this folder's repository, owner/repo#N, or the pull request's URL. Without PR it opens the pull
request of the branch checked out here. It reads and writes GitHub through the gh CLI.

\`claudesaurus projects\` is an experiment: it shows your Claude Code Projects (claude.ai/code),
their messages and their threads, read-only. It uses Claude Code's own sign-in and an
undocumented API, so a Claude Code release can break it.

options:
  --agent NAME       chat with another agent for this run: codex, grok, cursor, antigravity,
                     opencode, kiro, muse or pi. /agent in the chat switches for good
  --model NAME       start with this model, such as opus, sonnet or haiku
  --effort LEVEL     start with this effort: low, medium, high, xhigh or max
  --mode MODE        start in this permission mode: default, acceptEdits, plan, auto or
                     bypassPermissions
  --continue         reopen the latest session in this directory
  --resume ID        reopen the session with this id
  --setup            download what the app needs now, without opening a chat
  --remove-rex-actions
                     take the Claudesaurus split actions out of Rex's command palette
  --version          print the version
  --help             print this help

examples:
  claudesaurus
  claudesaurus --model opus --effort high
  claudesaurus --continue
  claudesaurus --agent codex
  claudesaurus pr 15
  claudesaurus pr backyardbit/claudesaurus#15
`;

const appRoot = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const { version } = JSON.parse(readFileSync(path.join(appRoot, "package.json"), "utf8"));
const args = process.argv.slice(2);
const ownerPid = process.env.CLAUDESAURUS_OWNER_PID || String(process.pid);

const home = runtimeHome();
const inRuntimeHome = isInsideDir(appRoot, home);
const fromSource = !inRuntimeHome && existsSync(path.join(appRoot, "node_modules"));
const packaged = !fromSource || process.env.CLAUDESAURUS_PACKAGED === "1";

if (
  packaged &&
  !process.env.CLAUDESAURUS_DELEGATED &&
  !args.includes("--setup") &&
  !args.includes("--remove-rex-actions")
) {
  const newer = latestInstalledVersion(home, version);
  const newerBin = newer ? path.join(newer.root, "bin", "claudesaurus.mjs") : null;
  if (newerBin && existsSync(newerBin)) {
    const delegated = spawnSync(process.execPath, [newerBin, ...args], {
      stdio: "inherit",
      env: {
        ...process.env,
        CLAUDESAURUS_OWNER_PID: ownerPid,
        CLAUDESAURUS_PACKAGED: "1",
        CLAUDESAURUS_DELEGATED: "1",
      },
    });
    process.exit(delegated.status ?? 1);
  }
}

if (args.includes("--help") || args.includes("-h")) {
  process.stdout.write(USAGE);
  process.exit(0);
}
if (args.includes("--version")) {
  console.log(version);
  process.exit(0);
}

if (args.includes("--remove-rex-actions")) {
  removeRexActions();
  console.log("Removed the Claudesaurus actions from Rex's command palette.");
  process.exit(0);
}

const launcher = process.env.CLAUDESAURUS_LAUNCHER;
const command = launcher ? [launcher] : [process.execPath, fileURLToPath(import.meta.url)];

function updateRexActions(sourceRoot) {
  if (!existsSync(path.join(sourceRoot, "rex", "claudesaurus.lua"))) return;
  try {
    installRexActions(sourceRoot, command);
  } catch (error) {
    console.error(`claudesaurus: could not add the Rex palette actions: ${error.message}`);
  }
}

updateRexActions(appRoot);

const initialRoot =
  fromSource || (inRuntimeHome && isRuntimeReady(appRoot))
    ? appRoot
    : prepareRuntime(appRoot, version);

if (args.includes("--setup")) {
  console.log(`Claudesaurus ${version} is ready in ${initialRoot}`);
  process.exit(0);
}

const VIEWERS = ["pr", "projects"];
let currentRoot = initialRoot;
let currentVersion = version;
let currentArgs = resolveResumeFileArgs(args);

while (true) {
  const viewer = VIEWERS.includes(currentArgs[0]) ? currentArgs[0] : null;
  const entry = path.join(currentRoot, "dist", viewer ? `${viewer}.cjs` : "main.cjs");
  if (!existsSync(entry)) {
    console.error("claudesaurus: not built yet. Run `pnpm build` in the claudesaurus folder.");
    process.exit(1);
  }

  const require = createRequire(path.join(currentRoot, "bin", "claudesaurus.mjs"));
  const pixelBin = path.join(
    path.dirname(require.resolve("@zenbu-labs/pixel/package.json")),
    "dist",
    "bin.js",
  );
  const restartFile = path.join(os.tmpdir(), `claudesaurus-restart-${process.pid}.json`);
  rmSync(restartFile, { force: true });

  const appArgs = viewer ? currentArgs.slice(1) : currentArgs;
  const relay =
    !viewer && process.env.REX_BLOCK
      ? require(path.join(currentRoot, "dist/rexCursor.cjs")).rexCursor()
      : undefined;
  const child = spawn(process.execPath, [pixelBin, entry, "--", ...appArgs], {
    stdio: "inherit",
    env: {
      ...process.env,
      PIXEL_CHAT_STREAM: relay?.socket,
      PIXEL_WEB_STRIPE_PX: process.env.PIXEL_WEB_STRIPE_PX ?? "32",
      CLAUDESAURUS_NODE: process.execPath,
      CLAUDESAURUS_OWNER_PID: ownerPid,
      CLAUDESAURUS_COMMAND: JSON.stringify(command),
      CLAUDESAURUS_VERSION: currentVersion,
      CLAUDESAURUS_PACKAGED: packaged ? "1" : "0",
      CLAUDESAURUS_RESTART_FILE: restartFile,
    },
  });

  const forward = (signal) => child.kill(signal);
  const signals = ["SIGINT", "SIGHUP", "SIGTERM"];
  for (const signal of signals) process.on(signal, forward);
  const [status] = await once(child, "close").finally(() => {
    for (const signal of signals) process.off(signal, forward);
    relay?.close();
  });
  if (!existsSync(restartFile)) {
    process.exit(status ?? 1);
  }

  let request = {};
  try {
    request = JSON.parse(readFileSync(restartFile, "utf8"));
  } catch {
    process.exit(status ?? 1);
  } finally {
    rmSync(restartFile, { force: true });
  }

  if (request.root && request.version && isRuntimeReady(request.root)) {
    currentRoot = request.root;
    currentVersion = request.version;
    updateRexActions(currentRoot);
  } else if (packaged) {
    const newer = latestInstalledVersion(runtimeHome(), currentVersion);
    if (newer) {
      currentRoot = newer.root;
      currentVersion = newer.version;
      updateRexActions(currentRoot);
    }
  }
  currentArgs = restartArgs(currentArgs, request);
}
