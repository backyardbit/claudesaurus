import { execFileSync } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";

export const root = fileURLToPath(new URL("../..", import.meta.url));
export const rex = (...args) => execFileSync("rex", args, { encoding: "utf8" });
export function appPid(block) {
  if (!/^block:[a-f0-9-]+$/.test(block)) throw new Error("Give a full Rex block ID.");
  const { title } = JSON.parse(rex("block", "call", "-s", block, "-b", block, "title", "{}"));
  if (!/^Claudesaurus · Native [a-f0-9]{8}$/.test(title))
    throw new Error("This block is not a native chat.");
  const binary = path.join(root, "dist/native/Claudesaurus");
  const processes = execFileSync("ps", ["-axo", "pid=,command="], { encoding: "utf8" })
    .split("\n")
    .map((line) => line.trim().match(/^(\d+)\s+(.+)$/))
    .filter((entry) => entry && entry[2] === `${binary} ${title}`);
  if (processes.length !== 1)
    throw new Error("No unique helper from this checkout for the selected pane.");
  return Number(processes[0][1]);
}
