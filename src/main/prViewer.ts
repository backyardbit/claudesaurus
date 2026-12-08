import { execFile } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { parseArgs, promisify } from "node:util";
import { z } from "zod";
import {
  PR_CHANNEL,
  type PrHandoffResult,
  PULL_REQUEST_METHODS,
  type PullRequestRef,
} from "../shared/pr";
import { sendToChat } from "./chatSocket";
import { startDebugCapture } from "./debug";
import { openPage } from "./page";
import { createGitHub, resolvePullRequestTarget } from "./pr/github";
import { createResumeReporter, ownerPid, resumeCommand, takeResumeToken } from "./resume";
import { focusPane, openChatPane } from "./rexPanes";

const run = promisify(execFile);
const cwd = process.cwd();
const resumeToken = takeResumeToken();

const output = async (command: string, args: string[], dir: string) =>
  (await run(command, args, { cwd: dir })).stdout.trim();

async function checkOutPullRequest(
  dir: string,
  reference: PullRequestRef,
  mode: "worktree" | "local",
): Promise<Omit<PrHandoffResult, "chat">> {
  const root = await output("git", ["rev-parse", "--show-toplevel"], dir).catch(() => null);
  if (!root)
    throw new Error("This folder is not a git checkout, so there is nowhere to check out.");
  const repo = await output(
    "gh",
    ["repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner"],
    root,
  ).catch(() => null);
  if (repo?.toLowerCase() !== reference.repository.toLowerCase()) {
    throw new Error(`This folder is not a checkout of ${reference.repository}.`);
  }
  let where = root;
  if (mode === "worktree") {
    where = path.join(
      path.dirname(root),
      `${path.basename(root)}-worktrees`,
      `pr-${reference.number}`,
    );
    if (!fs.existsSync(where)) await output("git", ["worktree", "add", "--detach", where], root);
  }
  const checkoutErr = await run(
    "gh",
    ["pr", "checkout", String(reference.number), "-R", reference.repository],
    { cwd: where },
  ).then(
    () => null,
    (error: Error & { stderr?: string }) => error.stderr?.trim() || error.message,
  );
  const branch = await output("git", ["branch", "--show-current"], where).then(
    (b) => b || null,
    () => null,
  );
  if (checkoutErr !== null && branch === null) throw new Error(checkoutErr);
  const isOnPullRequestHead = await Promise.all([
    output("git", ["rev-parse", "HEAD"], where),
    output(
      "gh",
      [
        "pr",
        "view",
        String(reference.number),
        "-R",
        reference.repository,
        "--json",
        "headRefOid",
        "--jq",
        ".headRefOid",
      ],
      where,
    ),
  ]).then(
    ([head, prHead]) => head === prHead,
    () => false,
  );
  return { cwd: where, branch, isOnPullRequestHead };
}

const MethodSchema = z.enum(PULL_REQUEST_METHODS);
const HandoffSchema = z.object({
  reference: z.object({ repository: z.string(), number: z.number().int().positive() }),
  prompt: z.string().nullable(),
  checkout: z.enum(["worktree", "local"]).nullable(),
});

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
  const github = createGitHub({ cwd });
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

  const { root, view } = openPage({
    name: target,
    html: path.join("pr", "index.html"),
    onQuit: () => {
      resume.clear();
      root.stop();
    },
  });
  root.setTitle(target);
  const debugDir = process.env.CLAUDESAURUS_DEBUG_DIR;
  if (debugDir) startDebugCapture(debugDir, view.webContents, root);

  view.webContents.ipc.handle(PR_CHANNEL, async (event, operation: string, ...args) => {
    if (event.senderFrame !== view.webContents.mainFrame) {
      throw new Error("Only the viewer page may ask.");
    }
    if (operation === "target") return { reference, openedFromChat: chat !== null };
    if (operation === "call") {
      const method = MethodSchema.parse(args[0]);
      // SAFETY: the page's preload sends each method its own input type, and the GitHub layer
      // checks every repository, number and node id in it before using them.
      return github[method](args[1] as never);
    }
    if (operation === "handoff") {
      const handoff = HandoffSchema.parse(args[0]);
      if (handoff.checkout !== null) {
        const checkout = await checkOutPullRequest(cwd, handoff.reference, handoff.checkout);
        await openChatPane(checkout.cwd, handoff.prompt);
        return { chat: "new", ...checkout };
      }
      if (chat && handoff.prompt !== null) {
        try {
          await sendToChat(chat.socket, { type: "draft", text: handoff.prompt });
          if (chat.block) await focusPane(chat.block);
          return { chat: "opened-from", cwd, branch: null, isOnPullRequestHead: true };
        } catch {}
      }
      await openChatPane(cwd, handoff.prompt);
      return { chat: "new", cwd, branch: null, isOnPullRequestHead: true };
    }
    throw new Error(`No such request: ${operation}`);
  });

  view.webContents.ipc.on(PR_CHANNEL, (event, operation: string, text) => {
    if (event.senderFrame !== view.webContents.mainFrame) return;
    if (operation === "copy") root.setClipboard(z.string().parse(text));
    if (operation === "quit") {
      resume.clear();
      root.stop();
    }
  });
}

main().catch((error: Error) => {
  process.stderr.write(`claudesaurus pr: ${error.message}\n`);
  process.exit(1);
});
