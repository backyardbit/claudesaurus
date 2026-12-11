import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { fileURLToPath } from "node:url";

export const rex = (...args) => execFileSync("rex", args, { encoding: "utf8" });

export function repairElectron() {
  if (process.platform !== "darwin") return;
  const pixel = fs.realpathSync(
    fileURLToPath(new URL("../../node_modules/@zenbu-labs/pixel", import.meta.url)),
  );
  const verify = (stdio) =>
    execFileSync("codesign", ["--verify", "--deep", `${pixel}/electron/dist/Electron.app`], {
      stdio,
    });
  try {
    verify("ignore");
  } catch {
    execFileSync(process.execPath, ["scripts/postinstall.mjs"], { cwd: pixel, stdio: "inherit" });
    verify("inherit");
  }
}

export function appPid(block) {
  const { foreground } = JSON.parse(rex("block", "call", "-b", block, "process"));
  const processes = execFileSync("ps", ["-axo", "pid=,ppid=,comm="], { encoding: "utf8" })
    .split("\n")
    .map((line) => line.trim().match(/^(\d+)\s+(\d+)\s+(.*)$/))
    .filter(Boolean)
    .map(([, pid, parent, command]) => ({ pid, parent, name: command.split("/").pop() }));
  const queue = [String(foreground?.pid)];
  for (const parent of queue) {
    for (const child of processes.filter((process) => process.parent === parent)) {
      if (child.name === "pixel" && debugPort(child.pid)) return child.pid;
      queue.push(child.pid);
    }
  }
  throw new Error(`no Claudesaurus is running in ${block}`);
}

export function debugPort(pid) {
  let sockets = "";
  try {
    sockets =
      process.platform === "linux"
        ? execFileSync("ss", ["-ltnp"], { encoding: "utf8" })
            .split("\n")
            .filter((line) => line.includes(`pid=${pid},`))
            .join("\n")
        : execFileSync("lsof", ["-nP", "-a", "-p", pid, "-iTCP", "-sTCP:LISTEN"], {
            encoding: "utf8",
          });
  } catch {
    return undefined;
  }
  return sockets.match(/127\.0\.0\.1:(\d+)/)?.[1];
}

export async function evaluate(port, expression) {
  const targets = await (await fetch(`http://127.0.0.1:${port}/json`)).json();
  const page = targets.find((target) => target.type === "page" && target.url.includes("dist/ui"));
  const socket = new WebSocket(page.webSocketDebuggerUrl);
  return new Promise((resolve, reject) => {
    socket.onerror = reject;
    socket.onopen = () =>
      socket.send(
        JSON.stringify({
          id: 1,
          method: "Runtime.evaluate",
          params: { expression, returnByValue: true, awaitPromise: true },
        }),
      );
    socket.onmessage = (event) => {
      const { result, exceptionDetails } = JSON.parse(event.data).result;
      if (exceptionDetails) reject(new Error(exceptionDetails.exception?.description));
      else resolve(result.value);
      socket.close();
    };
  });
}
