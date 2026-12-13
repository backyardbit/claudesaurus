import { spawn } from "node:child_process";
import fs from "node:fs";

const READY_TIMEOUT_MS = 15_000;
const READY_POLL_MS = 50;

const linkFolder = (key: string) => `.local/state/claudesaurus/links/${key}`;

export function remoteSockets(key: string) {
  const folder = `~/${linkFolder(key)}`;
  return { parent: `${folder}/parent.sock`, chat: `${folder}/chat.sock` };
}

export type Link = { localChat: string; close(): void };

export function openLink(options: {
  host: string;
  session: string;
  key: string;
  parentSocket: string;
  localChat: string;
}): Promise<Link> {
  const remote = remoteSockets(options.key);
  fs.rmSync(options.localChat, { force: true });
  const forward = spawn(
    "rex",
    [
      "-S",
      options.host,
      "forward",
      "new",
      "-s",
      options.session,
      "-R",
      `${remote.parent}:${options.parentSocket}`,
      "-L",
      `${options.localChat}:${remote.chat}`,
    ],
    { stdio: ["ignore", "ignore", "pipe"] },
  );
  let stderr = "";
  forward.stderr.setEncoding("utf8").on("data", (chunk: string) => {
    stderr += chunk;
  });
  const link: Link = {
    localChat: options.localChat,
    close() {
      forward.kill();
      fs.rmSync(options.localChat, { force: true });
    },
  };
  return new Promise((resolve, reject) => {
    const giveUp = Date.now() + READY_TIMEOUT_MS;
    const fail = (why: string) => {
      clearInterval(poll);
      link.close();
      reject(new Error(`Rex could not link this chat to ${options.host}: ${why}`));
    };
    forward.on("error", (error) => fail(error.message));
    forward.once("close", () =>
      fail(stderr.replace(/^Error: /, "").trim() || "rex forward stopped."),
    );
    const poll = setInterval(() => {
      if (
        forward.exitCode === null &&
        forward.signalCode === null &&
        fs.existsSync(options.localChat)
      ) {
        clearInterval(poll);
        forward.removeAllListeners("close");
        forward.on("exit", () => fs.rmSync(options.localChat, { force: true }));
        resolve(link);
      } else if (Date.now() > giveUp) fail("rex forward did not start in time.");
    }, READY_POLL_MS);
  });
}
