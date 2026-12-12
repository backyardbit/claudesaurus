import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { expect, test } from "vitest";
import { ensureVersion, sweep } from "./hostCheck";

const release = (version: string) => ({ version, url: `https://x/${version}.tgz`, sha256: null });

function host(versions: (string | null)[], latest: string | null, installs = true) {
  const installed: string[] = [];
  return {
    installed,
    deps: {
      installed: () => versions.shift() ?? null,
      latest: async () => (latest ? release(latest) : null),
      install: async (r: { version: string }) => {
        installed.push(r.version);
        return installs;
      },
    },
  };
}

test("a machine that is new enough is left alone", async () => {
  const h = host(["0.15.0"], "0.16.0");
  await expect(ensureVersion("0.15.0", h.deps)).resolves.toEqual({
    ok: true,
    version: "0.15.0",
    updated: false,
  });
  expect(h.installed).toEqual([]);
});

test("an older machine gets the newest release, and says what it runs then", async () => {
  const h = host(["0.14.0", "0.16.0"], "0.16.0");
  await expect(ensureVersion("0.15.0", h.deps)).resolves.toEqual({
    ok: true,
    version: "0.16.0",
    updated: true,
  });
  expect(h.installed).toEqual(["0.16.0"]);
});

test("it says why when it cannot bring the machine up to date", async () => {
  await expect(ensureVersion("0.15.0", host([null], "0.16.0").deps)).resolves.toEqual({
    ok: false,
    reason: "Claudesaurus is not installed there",
  });
  await expect(ensureVersion("0.15.0", host(["0.14.0"], "0.14.0").deps)).resolves.toEqual({
    ok: false,
    reason:
      "it has 0.14.0, and the newest release, 0.14.0, is older than the 0.15.0 this chat needs",
  });
  await expect(ensureVersion("0.15.0", host(["0.14.0"], null).deps)).resolves.toMatchObject({
    ok: false,
    reason: "it has 0.14.0, and it could not find the newest release",
  });
  await expect(
    ensureVersion("0.15.0", host(["0.14.0"], "0.15.0", false).deps),
  ).resolves.toMatchObject({ ok: false, reason: expect.stringContaining("another update") });
  await expect(ensureVersion("0.15.0", host(["0.14.0", "0.14.0"], "0.15.0").deps)).resolves.toEqual(
    {
      ok: false,
      reason: "it installed 0.15.0, but claudesaurus still runs 0.14.0",
    },
  );
});

test("a check sweeps up what old checks and links left, and nothing newer or in use", () => {
  const folder = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-sweep-"));
  const old = Date.now() / 1000 - 2 * 3600;
  const names = ["claudesaurus-check-old", "claudesaurus-check-new", "other-old", "link-empty"];
  for (const name of [...names, "link-live"]) fs.mkdirSync(path.join(folder, name));
  fs.writeFileSync(path.join(folder, "claudesaurus-check-old", "result.json"), "{}");
  fs.writeFileSync(path.join(folder, "link-live", "chat.sock"), "");
  for (const name of ["claudesaurus-check-old", "other-old", "link-empty", "link-live"]) {
    fs.utimesSync(path.join(folder, name), old, old);
  }
  sweep(folder, "claudesaurus-check-", false);
  sweep(folder, "link-", true);
  expect(fs.readdirSync(folder).sort()).toEqual([
    "claudesaurus-check-new",
    "link-live",
    "other-old",
  ]);
  fs.rmSync(folder, { recursive: true, force: true });
});
