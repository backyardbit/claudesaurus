import { execFileSync } from "node:child_process";
import { appPid, rex, root } from "./lib/app.mjs";

const [command, ...args] = process.argv.slice(2);
if (command === "open") {
  execFileSync("pnpm", ["build"], { cwd: root, stdio: "inherit" });
  execFileSync("python3", ["scripts/native.py", ...args], { cwd: root, stdio: "inherit" });
} else if (command === "close" && args.length === 1) {
  appPid(args[0]);
  rex("send-key", "-s", args[0], "-b", args[0], "ctrl+q");
} else if (command === "status" && args.length === 1) {
  console.log(
    appPid(args[0]),
    rex("block", "call", "-s", args[0], "-b", args[0], "program_status", "{}"),
  );
} else {
  console.error("pnpm pane open [HOST] [OPTIONS] | status BLOCK | close BLOCK");
  process.exitCode = 1;
}
