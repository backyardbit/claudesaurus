#!/usr/bin/env node
import { spawn, spawnSync } from "node:child_process";
import { randomUUID } from "node:crypto";
import { existsSync, readFileSync, rmSync } from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { installRexActions, removeRexActions } from "./rex-actions.mjs";
import {
  isInsideDir,
  isRuntimeReady,
  latestInstalledVersion,
  prepareRuntime,
  resolveResumeFileArgs,
  runtimeHome,
} from "./runtime.mjs";

const USAGE = `usage: claudesaurus [options]
       claudesaurus pr [PR]
       claudesaurus projects

Run claudesaurus in a Mac or Linux Rex terminal to open the chat in that pane.
Use claudesaurus odyssey for a Linux host, or claudesaurus local for a separate local session.
Use --session ID to add a tab, --cwd PATH for a project and --check for offline QA.

\`claudesaurus pr\` opens a GitHub pull request to read and review instead: PR is a number of
this folder's repository, owner/repo#N, or the pull request's URL. Without PR it opens the pull
request of the branch checked out here. It reads and writes GitHub through the gh CLI.

\`claudesaurus projects\` is an experiment: it shows your Claude Code Projects (claude.ai/code),
their messages and their threads. It uses Claude Code's own sign-in and an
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

const configureMac =
  process.platform === "darwin" && !args.includes("--check") && !args.includes("--from-rex");
if (configureMac) updateRexActions(appRoot);

const initialRoot =
  fromSource || (inRuntimeHome && isRuntimeReady(appRoot))
    ? appRoot
    : prepareRuntime(appRoot, version);

if (configureMac && (packaged || args.includes("--setup"))) {
  const registration = spawnSync(
    path.join(initialRoot, "dist/native/Claudesaurus"),
    ["--register-links", process.env.PATH, ...command],
    { stdio: "inherit" },
  );
  if (registration.status !== 0) {
    console.error("Could not register the Mac helper for Linux Rex panes.");
    if (args.includes("--setup")) process.exit(1);
  }
}

if (args.includes("--setup")) {
  console.log(`Claudesaurus ${version} is ready in ${initialRoot}`);
  process.exit(0);
}

const options = resolveResumeFileArgs(args);
const viewer = options[0] === "pr" || options[0] === "projects" ? options.shift() : null;
if (viewer) {
  const target = options[0] && !options[0].startsWith("-") ? options.shift() : null;
  options.push("--view", viewer);
  if (target) options.push("--target", target);
}
if (!existsSync(path.join(initialRoot, "dist/native/host.cjs"))) {
  console.error("Run pnpm build to build the native app.");
  process.exit(1);
}
if (process.platform !== "darwin" && options.includes("--check")) {
  const probe = spawnSync(
    process.execPath,
    ["--input-type=module", "-e", 'await import("@agentclientprotocol/claude-agent-acp")'],
    { cwd: initialRoot, stdio: "inherit" },
  );
  process.exit(probe.status ?? 1);
}
const readyFile = path.join(home, `.ready-${randomUUID()}`);
const updater =
  process.platform === "darwin" &&
  packaged &&
  !options.includes("--check") &&
  process.env.CLAUDESAURUS_NO_AUTO_UPDATE !== "1"
    ? createRequire(import.meta.url)(
        path.join(initialRoot, "dist/native/updater.cjs"),
      ).startAutoUpdater({
        currentVersion: version,
        readyFile,
        nodePath: process.execPath,
        releaseUrl: process.env.CLAUDESAURUS_UPDATE_URL,
        onUpdateReady(update) {
          if (!options.includes("--here") && !process.env.REX_BLOCK)
            console.error("Claudesaurus", update.version, "will be used on next launch.");
        },
      })
    : null;
const result = spawn("python3", ["-I", path.join(initialRoot, "scripts/native.py"), ...options], {
  stdio: "inherit",
  env: {
    ...process.env,
    CHAT_UPDATE_FILE: updater ? readyFile : "",
    CLAUDESAURUS_OWNER_PID: ownerPid,
    CLAUDESAURUS_PACKAGED: packaged ? "1" : "0",
    CLAUDESAURUS_COMMAND: JSON.stringify(command),
    PATH: path.dirname(process.execPath) + path.delimiter + process.env.PATH,
  },
});
result.once("close", () => {
  if (updater) rmSync(readyFile, { force: true });
});
result.once("error", (error) => {
  console.error(error.message);
  updater?.stop();
  process.exitCode = 1;
});
result.once("exit", (code) => {
  updater?.stop();
  process.exitCode = code ?? 1;
});
