import { execFile } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { promisify } from "node:util";
import { z } from "zod";
import { rexSetThemeArgs, type TerminalTheme, THEME_ENV } from "./theme";

const run = promisify(execFile);

export const rexBlock = process.env.REX_BLOCK ?? null;

export const rex = (args: string[]) => run("rex", args);

export const onHost = (host: string | null) => (host ? ["-S", host] : []);

export async function rexJson<S extends z.ZodType>(args: string[], schema: S): Promise<z.infer<S>> {
  const { stdout } = await rex(args);
  return schema.parse(JSON.parse(stdout));
}

export function themeEnvArgs(theme: TerminalTheme | null): string[] {
  return theme ? ["--env", `${THEME_ENV}=${JSON.stringify(theme)}`] : [];
}

export async function setBlockTheme(
  block: string,
  theme: TerminalTheme | null,
  host: string | null = null,
) {
  if (!theme) return;
  await rex([
    ...onHost(host),
    "block",
    "call",
    "-s",
    block,
    "-b",
    block,
    "set_theme",
    JSON.stringify(rexSetThemeArgs(theme)),
  ]).catch(() => {});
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

async function splitWithClaudesaurus(
  cwd: string,
  label: string,
  args: string[],
  theme: TerminalTheme | null,
) {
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
      ...themeEnvArgs(theme),
      "--json",
      "--",
      ...claudesaurusCommand(),
      ...args,
    ],
    z.object({ block_ids: z.array(z.string()) }),
  );
  const block = parsed.block_ids[0] ?? null;
  if (block) void setBlockTheme(block, theme);
  return block;
}

export const openInRexClient = (url: string) => rex(["open", url]);

const BlockPlaceSchema = z.object({
  session_id: z.string(),
  block: z.object({ window_id: z.string() }),
});

export async function renameChatTab(block: string, title: string, current: () => boolean) {
  const place = await rexJson(["block", "inspect", "-s", block, block, "--json"], BlockPlaceSchema);
  if (current())
    await rex(["window", "rename", "-s", place.session_id, "--", place.block.window_id, title]);
}

export async function focusPane(block: string, host: string | null = null) {
  await rex([...onHost(host), "focus", "-s", block, block]).catch(() => {});
  try {
    const place = await rexJson(
      [...onHost(host), "block", "inspect", "-s", block, block, "--json"],
      BlockPlaceSchema,
    );
    await rex([
      ...onHost(host),
      "do",
      "session.select",
      `session_id=${place.session_id}`,
      `window_id=${place.block.window_id}`,
    ]);
  } catch {}
}

export async function openChatPane(
  cwd: string,
  draft: string | null,
  theme: TerminalTheme | null = null,
) {
  const args: string[] = [];
  if (draft !== null) {
    const file = path.join(
      fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-draft-")),
      "draft.md",
    );
    fs.writeFileSync(file, draft);
    args.push("--draft-file", file);
  }
  return splitWithClaudesaurus(cwd, "Claudesaurus", args, theme);
}

export function openForkPane(cwd: string, args: string[], theme: TerminalTheme | null) {
  return splitWithClaudesaurus(cwd, "Claudesaurus", args, theme);
}

export function openProjectsPane(cwd: string, projectId: string, theme: TerminalTheme | null) {
  return splitWithClaudesaurus(cwd, "Claude Projects", ["projects", projectId], theme);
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
