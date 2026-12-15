import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { expect, test, vi } from "vitest";
import { createThreadNamer, lunaTitle } from "./threadTitle";

test("only the first text prompt names a new thread, even if the chat switches", async () => {
  const generate = vi.fn(async () => ' "Invoice CSV export"\n');
  const publish = vi.fn();
  const namer = createThreadNamer(generate, publish);
  await namer.prompt("ignored");
  namer.start("first");
  await namer.prompt(" ");
  const naming = namer.prompt("fix export");
  const follow = namer.prompt("follow-up");
  namer.start(null);
  await namer.prompt("resumed");
  await Promise.all([naming, follow]);
  expect(generate.mock.calls).toEqual([["fix export"]]);
  expect(publish.mock.calls).toEqual([["first", "Invoice CSV export"]]);
});

test("failed and invalid titles leave the fallback intact", async () => {
  const publish = vi.fn();
  const namer = createThreadNamer(async (text) => {
    if (text === "missing") throw new Error("unavailable");
    return text;
  }, publish);
  for (const text of ["missing", "two\nlines", "a\x1bb", "界".repeat(50), '""']) {
    namer.start("new");
    await namer.prompt(text);
  }
  expect(publish).not.toHaveBeenCalled();
});

test("Codex runs Luna ephemerally and receives only the bounded excerpt on stdin", async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "thread-title-"));
  const cli = path.join(dir, "codex");
  try {
    fs.writeFileSync(cli, '#!/bin/sh\necho "$@"\ncat', { mode: 0o700 });
    const [args, , data] = (
      await lunaTitle(`${"a".repeat(2000)}private`, { CODEX_PATH: cli })
    ).split("\n");
    expect(args).toContain("--model gpt-6-luna");
    expect(args).toContain("--ephemeral");
    expect(args).not.toContain("aaaa");
    expect(data).toBe(JSON.stringify("a".repeat(2000)));
  } finally {
    fs.rmSync(dir, { recursive: true });
  }
});
