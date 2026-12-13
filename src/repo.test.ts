import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { expect, test } from "vitest";
import { z } from "zod";
import { PNPM } from "../bin/runtime.mjs";

const root = fileURLToPath(new URL("..", import.meta.url));
const read = (file: string) => fs.readFileSync(path.join(root, file), "utf8");

function files(directory: string, pattern: RegExp) {
  return fs
    .readdirSync(path.join(root, directory), { recursive: true, encoding: "utf8" })
    .filter((file) => pattern.test(file))
    .map((file) => path.join(directory, file));
}

function matches(file: string, pattern: RegExp) {
  return read(file)
    .split("\n")
    .filter((line) => pattern.test(line))
    .map((line) => `${file}: ${line.trim()}`);
}

const pageCss = files("src/ui", /\.css$/);

test("development, CI and the installed app use one pnpm, since pnpm 10 hashes patches differently", () => {
  const { packageManager } = z
    .object({ packageManager: z.string() })
    .parse(JSON.parse(read("package.json")));
  expect(packageManager).toBe(PNPM);
  expect(read(".github/workflows/package.yml")).toContain(`npm install --global ${PNPM}\n`);
});

test("the conversation's scroller is opaque, so Chromium scrolls it on its own layer and PixelGUI redraws only the new strip", () => {
  const rule = read("src/ui/styles.css").match(/^\.scroller \{[^}]*\}/m)?.[0];
  expect(rule).toMatch(/^ {2}background: var\(--bg\);$/m);
});

test("the chat page has no CSS animation: every frame is redrawn in the terminal", () => {
  expect(pageCss.flatMap((file) => matches(file, /@keyframes|\banimation(?:-[a-z]+)*:/))).toEqual(
    [],
  );
});

test("text, backgrounds and borders take their colors from the theme variables", () => {
  const literal =
    /^\s*(?:color|background|border|outline)[\w-]*:.*(?:#[\da-f]{3,8}\b|rgba?\(|hsl)/i;
  expect(pageCss.flatMap((file) => matches(file, literal))).toEqual([]);
});

test("an invariant test named Module.theorem cites a theorem of the Lean model", () => {
  const theorems = files("formal/Invariants", /\.lean$/).flatMap((file) => {
    const source = read(file);
    const module = source.match(/^namespace Invariants\.(\w+)/m)?.[1];
    return [...source.matchAll(/^theorem (\w+)/gm)].map(([, name]) => `${module}.${name}`);
  });
  const cited = files("src", /invariants\.test\.ts$/).flatMap((file) =>
    [...read(file).matchAll(/^test(?:\.fails)?\("([A-Z]\w+\.\w+)/gm)].map(([, name]) => name),
  );
  expect(cited.length).toBeGreaterThan(0);
  expect(cited.filter((name) => !theorems.includes(`${name}`))).toEqual([]);
});
