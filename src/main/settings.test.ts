import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { afterEach, expect, test } from "vitest";
import { loadSettings, saveSettings } from "./settings";

const dirs: string[] = [];

function tempFile() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-settings-"));
  dirs.push(dir);
  return path.join(dir, "settings.json");
}

afterEach(() => {
  for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});

test("returns defaults when the file is missing or malformed", () => {
  expect(loadSettings(tempFile())).toEqual({
    drawing: "tiles",
    zen: false,
    agent: "claude",
    mode: "default",
  });
  const broken = tempFile();
  fs.writeFileSync(broken, "{not json");
  expect(loadSettings(broken).mode).toBe("default");
});

test("keeps valid settings and falls back on unknown mode values", () => {
  const file = tempFile();
  saveSettings({ drawing: "patches", zen: true, agent: "antigravity-acp", mode: "auto" }, file);
  expect(loadSettings(file)).toEqual({
    drawing: "patches",
    zen: true,
    agent: "antigravity-acp",
    mode: "auto",
  });
  fs.writeFileSync(file, JSON.stringify({ agent: "codex-acp", mode: "bogus" }));
  expect(loadSettings(file)).toEqual({
    drawing: "tiles",
    zen: false,
    agent: "codex-acp",
    mode: "default",
  });
});
