import { execFile } from "node:child_process";
import path from "node:path";
import { promisify } from "node:util";
import { z } from "zod";
import {
  PR_CHANNEL,
  type PrContext,
  type PrHandoffResult,
  PULL_REQUEST_METHODS,
  type PullRequestRef,
} from "../shared/pr";
import type { openPage } from "./page";
import { createGitHub } from "./pr/github";
import { openChatPane } from "./rexPanes";
import { blockExists, claimWorktree, occupy, release, worktreePool } from "./subagents";
import type { TerminalTheme } from "./theme";

const run = promisify(execFile);

const output = async (command: string, args: string[], dir: string) =>
  (await run(command, args, { cwd: dir })).stdout.trim();

export async function checkOutPullRequest(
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
  const checkOut = (cwd: string) =>
    run("gh", ["pr", "checkout", String(reference.number), "-R", reference.repository], {
      cwd,
    }).then(
      () => null,
      (error: Error & { stderr?: string }) => error.stderr?.trim() || error.message,
    );
  const name = `pr-${reference.number}-${Math.random().toString(36).slice(2, 6)}`;
  let where = mode === "worktree" ? await claimWorktree(root, name, null, blockExists) : root;
  let checkoutErr = await checkOut(where);
  const holder = checkoutErr?.match(/already (?:used by worktree|checked out) at '([^']+)'/)?.[1];
  if (mode === "worktree" && holder && path.dirname(holder) === worktreePool()) {
    release(where);
    where = path.join(path.dirname(where), path.basename(holder));
    checkoutErr = await checkOut(where);
  }
  const branch = await output("git", ["branch", "--show-current"], where).then(
    (b) => b || null,
    () => null,
  );
  if (checkoutErr !== null && branch === null) {
    if (where !== root) release(where);
    throw new Error(checkoutErr);
  }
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

type PageWebContents = ReturnType<typeof openPage>["view"]["webContents"];

export function attachPrIpc(options: {
  webContents: PageWebContents;
  cwd: string;
  theme?: () => TerminalTheme | null;
  target?: () => PrContext;
  sendDraft?: (text: string) => Promise<boolean> | boolean;
  onCopy: (text: string) => void;
  onQuit: () => void;
}) {
  let github: ReturnType<typeof createGitHub> | null = null;
  const client = () => {
    if (!github) github = createGitHub({ cwd: options.cwd });
    return github;
  };

  options.webContents.ipc.handle(PR_CHANNEL, async (event, operation: string, ...args) => {
    if (event.senderFrame !== options.webContents.mainFrame) {
      throw new Error("Only the viewer page may ask.");
    }
    if (operation === "target") {
      if (!options.target) throw new Error("No pull request target is bound to this window.");
      return options.target();
    }
    if (operation === "call") {
      const method = MethodSchema.parse(args[0]);
      // SAFETY: the page's preload sends each method its own input type, and the GitHub layer
      // checks every repository, number and node id in it before using them.
      return client()[method](args[1] as never);
    }
    if (operation === "handoff") {
      const handoff = HandoffSchema.parse(args[0]);
      if (handoff.checkout !== null) {
        const checkout = await checkOutPullRequest(
          options.cwd,
          handoff.reference,
          handoff.checkout,
        );
        const pane = await openChatPane(checkout.cwd, handoff.prompt, options.theme?.() ?? null);
        if (handoff.checkout === "worktree" && pane) occupy(checkout.cwd, pane);
        return { chat: "new", ...checkout };
      }
      if (options.sendDraft && handoff.prompt !== null) {
        const delivered = await options.sendDraft(handoff.prompt);
        if (delivered) {
          return {
            chat: "opened-from",
            cwd: options.cwd,
            branch: null,
            isOnPullRequestHead: true,
          };
        }
      }
      await openChatPane(options.cwd, handoff.prompt, options.theme?.() ?? null);
      return { chat: "new", cwd: options.cwd, branch: null, isOnPullRequestHead: true };
    }
    throw new Error(`No such request: ${operation}`);
  });

  options.webContents.ipc.on(PR_CHANNEL, (event, operation: string, text) => {
    if (event.senderFrame !== options.webContents.mainFrame) return;
    if (operation === "copy") options.onCopy(z.string().parse(text));
    if (operation === "quit") options.onQuit();
  });
}
