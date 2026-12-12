import { createRequire } from "node:module";
import path from "node:path";
import { parseArgs } from "node:util";

const { z } = createRequire(path.join(process.cwd(), "package.json"))("zod");

const STRING_FLAGS = [
  "model",
  "effort",
  "mode",
  "resume",
  "agent",
  "draft-file",
  "prompt-file",
  "result-file",
  "parent-block",
  "parent-socket",
  "chat-socket",
  "folder",
  "mode-ceiling",
];
const optionalString = z.string().optional().catch(undefined);
const FlagsSchema = z.object({
  model: optionalString,
  effort: optionalString,
  mode: optionalString,
  resume: optionalString,
  continue: z.boolean().optional().catch(undefined),
  agent: optionalString,
  "draft-file": optionalString,
  "prompt-file": optionalString,
  "result-file": optionalString,
  "parent-block": optionalString,
  "parent-socket": optionalString,
  "chat-socket": optionalString,
  folder: optionalString,
  "mode-ceiling": z.coerce.number().int().optional().catch(undefined),
});

const commandLines = [
  [],
  ["--model", "opus", "--effort=high", "--continue"],
  ["--model"],
  ["--model", "--continue"],
  ["--model=", "--mode", "plan"],
  ["--continue=yes"],
  ["--continue", "extra", "--unknown", "value", "--other=thing"],
  ["-h", "-abc", "--", "--model", "x"],
  ["--model", "a", "--model", "b"],
  ["--mode-ceiling", "3"],
  ["--mode-ceiling"],
  ["--mode-ceiling", "1.5"],
  ["--mode-ceiling", "abc"],
  ["--mode-ceiling", ""],
  ["--mode-ceiling", " 2 "],
  ["--mode-ceiling", "0x10"],
  ["--mode-ceiling", "0b101"],
  ["--mode-ceiling", "0o17"],
  ["--mode-ceiling", "0x"],
  ["--mode-ceiling", "+7"],
  ["--mode-ceiling", "-0x10"],
  ["--mode-ceiling", "1e2"],
  ["--mode-ceiling", "1_000"],
  ["--mode-ceiling", ".5e1"],
  ["--mode-ceiling", "5."],
  ["--mode-ceiling", "-1"],
  ["--mode-ceiling", "Infinity"],
  ["--mode-ceiling", "9007199254740993"],
  ["--mode-ceiling", "9007199254740991"],
  ["--mode-ceiling=4", "--resume", "-weird", "--agent", "--", "--draft-file", "d"],
  ["--=x", "--a=b=c", "---", "-", "--é=ü", "-é"],
  ["pr", "15", "--chat-socket", "/tmp/s.sock", "--chat-block", "b1"],
  ["--chat-socket=/tmp/s.sock", "owner/repo#3", "second"],
  ["--chat-block", "b1", ""],
  ["--chat-socket", "", "--chat-block", "b1", "7"],
  ["--chat-socket"],
  ["--chat-socket", "/tmp/s.sock", "--chat-block"],
  ["-3"],
  [
    "--parent-socket",
    "~/.local/state/claudesaurus/links/ab12/parent.sock",
    "--folder",
    "workspace/app",
  ],
  ["--chat-socket=~/x/chat.sock", "--folder=", "--parent-socket"],
  ["--folder", "/opt/app", "--folder", "."],
  [
    "--prompt-file",
    "p",
    "--result-file",
    "r",
    "--parent-block",
    "b",
    "--draft-file",
    "d",
    "--agent",
    "codex",
    "--resume",
    "s",
  ],
];

const chatOptions = {
  continue: { type: "boolean" },
  ...Object.fromEntries(STRING_FLAGS.map((name) => [name, { type: "string" }])),
};
const viewerOptions = { "chat-socket": { type: "string" }, "chat-block": { type: "string" } };

const cases = commandLines.map((args) => {
  const chat = parseArgs({ args, options: chatOptions, strict: false });
  const viewer = parseArgs({ args, options: viewerOptions, allowPositionals: true, strict: false });
  return {
    args,
    values: { ...chat.values },
    positionals: chat.positionals,
    flags: FlagsSchema.parse(chat.values),
    prValues: { ...viewer.values },
    prPositionals: viewer.positionals,
  };
});
process.stdout.write(`${cases.map((c) => JSON.stringify(c)).join("\n")}\n`);
