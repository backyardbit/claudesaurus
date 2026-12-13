import { execFile } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { parseArgs, promisify } from "node:util";
import { z } from "zod";
import { sendToChat } from "./chatSocket";
import { startDebugCapture } from "./debug";
import { openPage } from "./page";
import { resolvePullRequestTarget } from "./pr/github";
import { attachPrIpc } from "./prIpc";
import { createResumeReporter, ownerPid, resumeCommand, takeResumeToken } from "./resume";
import { focusPane } from "./rexPanes";

const run = promisify(execFile);
const cwd = process.cwd();
const resumeToken = takeResumeToken();

const output = async (command: string, args: string[], dir: string) =>
  (await run(command, args, { cwd: dir })).stdout.trim();

async function main() {
  const { values, positionals } = parseArgs({
    args: process.argv.slice(2),
    options: { "chat-socket": { type: "string" }, "chat-block": { type: "string" } },
    allowPositionals: true,
    strict: false,
  });
  const socket = z.string().optional().catch(undefined).parse(values["chat-socket"]);
  const chat = socket
    ? {
        socket,
        block: z
          .string()
          .nullable()
          .catch(null)
          .parse(values["chat-block"] ?? null),
      }
    : null;
  const arg =
    positionals[0] ||
    (await output("gh", ["pr", "view", "--json", "url", "--jq", ".url"], cwd).catch(() => {
      throw new Error(
        "This branch has no pull request. Name one: claudesaurus pr 15, claudesaurus pr owner/repo#15, or its URL.",
      );
    }));
  const reference = await resolvePullRequestTarget(arg, cwd);
  const resume = createResumeReporter({
    write: (seq) => {
      try {
        fs.writeSync(process.stdout.fd, seq);
      } catch {}
    },
    token: resumeToken,
    pid: ownerPid(),
    command: resumeCommand(),
    cwd,
  });
  const target = `${reference.repository}#${reference.number}`;
  resume.update({ version: 1, kind: "pr", target });
  process.on("SIGCONT", () => resume.rereport());

  const close = () => {
    resume.clear();
    root.stop();
  };

  const { root, view, theme } = openPage({
    name: target,
    html: path.join("pr", "index.html"),
    onQuit: close,
  });
  root.setTitle(target);
  const debugDir = process.env.CLAUDESAURUS_DEBUG_DIR;
  if (debugDir) startDebugCapture(debugDir, view.webContents, root);

  attachPrIpc({
    webContents: view.webContents,
    cwd,
    theme,
    target: () => ({ reference, openedFromChat: chat !== null }),
    sendDraft: chat
      ? async (text) => {
          try {
            await sendToChat(chat.socket, { type: "draft", text });
            if (chat.block) await focusPane(chat.block);
            return true;
          } catch {
            return false;
          }
        }
      : undefined,
    onCopy: (text) => root.setClipboard(text),
    onQuit: close,
  });
}

main().catch((error: Error) => {
  process.stderr.write(`claudesaurus pr: ${error.message}\n`);
  process.exit(1);
});
