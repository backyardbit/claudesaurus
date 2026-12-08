import { execFile } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { promisify } from "node:util";
import { z } from "zod";

const run = promisify(execFile);

export const rexBlock = process.env.REX_BLOCK ?? null;

export const rex = (args: string[]) => run("rex", args);

export async function rexJson<S extends z.ZodType>(args: string[], schema: S): Promise<z.infer<S>> {
  const { stdout } = await rex(args);
  return schema.parse(JSON.parse(stdout));
}

export function claudesaurusCommand() {
  const parsed = z
    .array(z.string())
    .safeParse(JSON.parse(process.env.CLAUDESAURUS_COMMAND ?? "[]"));
  if (!parsed.success || parsed.data.length === 0) {
    throw new Error("Claudesaurus does not know how to start itself here.");
  }
  return parsed.data;
}

async function splitWithClaudesaurus(cwd: string, label: string, args: string[]) {
  if (!rexBlock) throw new Error("Opening a pane needs Rex.");
  const parsed = await rexJson(
    [
      "split",
      "-b",
      rexBlock,
      "--cwd",
      cwd,
      "--label",
      label,
      "--json",
      "--",
      ...claudesaurusCommand(),
      ...args,
    ],
    z.object({ block_ids: z.array(z.string()) }),
  );
  return parsed.block_ids[0] ?? null;
}

let viewerBlock: string | null = null;

export async function openPullRequestPane(url: string, cwd: string, chatSocket: string) {
  if (viewerBlock) await rex(["block", "close", viewerBlock]).catch(() => {});
  const args = [
    "pr",
    url,
    "--chat-socket",
    chatSocket,
    ...(rexBlock ? ["--chat-block", rexBlock] : []),
  ];
  viewerBlock = await splitWithClaudesaurus(cwd, "Pull request", args);
}

export const openInRexClient = (url: string) => rex(["open", url]);

const BlockPlaceSchema = z.object({
  session_id: z.string(),
  block: z.object({ window_id: z.string() }),
});

export async function focusPane(block: string) {
  await rex(["focus", "-s", block, block]).catch(() => {});
  try {
    const place = await rexJson(
      ["block", "inspect", "-s", block, block, "--json"],
      BlockPlaceSchema,
    );
    await rex([
      "do",
      "session.select",
      `session_id=${place.session_id}`,
      `window_id=${place.block.window_id}`,
    ]);
  } catch {}
}

export async function openChatPane(cwd: string, draft: string | null) {
  const args: string[] = [];
  if (draft !== null) {
    const file = path.join(
      fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-draft-")),
      "draft.md",
    );
    fs.writeFileSync(file, draft);
    args.push("--draft-file", file);
  }
  await splitWithClaudesaurus(cwd, "Claudesaurus", args);
}

export function takeDraftFile(file: string | undefined) {
  if (!file) return null;
  try {
    const text = fs.readFileSync(file, "utf8");
    fs.rmSync(path.dirname(file), { recursive: true, force: true });
    return text;
  } catch {
    return null;
  }
}
