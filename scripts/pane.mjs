import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { appPid, debugPort, evaluate, repairElectron, rex } from "./lib/app.mjs";

const USAGE = `pnpm pane open [claudesaurus options]   build, and run this checkout in a Rex split
pnpm pane send BLOCK TEXT               type TEXT into it and press Enter
pnpm pane eval BLOCK EXPRESSION         evaluate in its page, awaiting promises
pnpm pane close BLOCK`;

const root = fileURLToPath(new URL("..", import.meta.url));
const [command, ...args] = process.argv.slice(2);

async function open(options) {
  repairElectron();
  execFileSync("pnpm", ["build"], { cwd: root, stdio: "inherit" });
  const block = rex("split", "-b", process.env.REX_BLOCK, "--focus=false").trim().split("\n").pop();
  const debug = path.join(root, ".tmp", `pane-${block.slice(-8)}`);
  const app = [
    "node",
    path.join(root, "bin/claudesaurus.mjs"),
    "--agent",
    "claude",
    "--model",
    "haiku",
  ];
  const words = ["env", `CLAUDESAURUS_DEBUG_DIR=${debug}`, ...app, "--effort", "low", ...options];
  rex("send", "-b", block, words.map((word) => `'${word}'`).join(" "));
  rex("send-key", "-b", block, "enter");
  const ready = () =>
    fs.existsSync(`${debug}/messages.jsonl`) &&
    fs.readFileSync(`${debug}/messages.jsonl`, "utf8").includes('"type":"session"');
  for (let tries = 0; tries < 60 && !ready(); tries += 1) {
    await new Promise((resolve) => setTimeout(resolve, 1000));
  }
  console.log(`${block}\n${debug}/page.png, messages.jsonl, notes.jsonl`);
}

if (command === "open") await open(args);
else if (command === "send" && args.length === 2) {
  rex("send", "-b", args[0], args[1]);
  rex("send-key", "-b", args[0], "enter");
} else if (command === "eval" && args.length === 2) {
  console.log(JSON.stringify(await evaluate(debugPort(appPid(args[0])), args[1])));
} else if (command === "close" && args.length === 1) rex("block", "close", args[0]);
else {
  console.error(USAGE);
  process.exit(1);
}
