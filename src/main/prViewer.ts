import { execFile } from "node:child_process";
import fs from "node:fs";
import { parseArgs, promisify } from "node:util";
import { z } from "zod";
import { openViewer } from "../native/viewer";
import { sendToChat } from "./chatSocket";
import { resolvePullRequestTarget } from "./pr/github";
import { createPrHandler } from "./prIpc";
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

  openViewer("pr", ({ copy, quit }) => ({
    close: () => resume.clear(),
    request: createPrHandler({
      cwd,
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
      onCopy: copy,
      onQuit: quit,
    }),
  }));
}

main().catch((error: Error) => {
  process.stderr.write(`claudesaurus pr: ${error.message}\n`);
  process.exit(1);
});
