import { spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { compareVersions, isSemver, runtimeHome } from "../../bin/runtime.mjs";
import { checkLatestRelease, installUpdate, LATEST_RELEASE_URL } from "./updater";
import { cacheHome, ErrorMessageSchema, statePath } from "./util";

export type HostCheck =
  | { ok: true; version: string; updated: boolean }
  | { ok: false; reason: string };

type Release = { version: string; url: string; sha256: string | null };

export async function ensureVersion(
  required: string,
  deps: {
    installed(): string | null;
    latest(current: string): Promise<Release | null>;
    install(release: Release, current: string): Promise<boolean>;
  },
): Promise<HostCheck> {
  const before = deps.installed();
  if (!before) return { ok: false, reason: "Claudesaurus is not installed there" };
  if (compareVersions(before, required) >= 0) return { ok: true, version: before, updated: false };
  const release = await deps.latest(before);
  if (!release) {
    return { ok: false, reason: `it has ${before}, and it could not find the newest release` };
  }
  if (compareVersions(release.version, required) < 0) {
    return {
      ok: false,
      reason: `it has ${before}, and the newest release, ${release.version}, is older than the ${required} this chat needs`,
    };
  }
  if (!(await deps.install(release, before))) {
    return { ok: false, reason: `another update of Claudesaurus is running there; try again soon` };
  }
  const after = deps.installed();
  return after && compareVersions(after, required) >= 0
    ? { ok: true, version: after, updated: true }
    : {
        ok: false,
        reason: `it installed ${release.version}, but claudesaurus still runs ${after}`,
      };
}

function installed() {
  const result = spawnSync("claudesaurus", ["--version"], { encoding: "utf8", timeout: 60_000 });
  const version = result.stdout?.trim().split("\n").pop() ?? "";
  return isSemver(version) ? version : null;
}

const SWEEP_AGE_MS = 60 * 60_000;

export function sweep(folder: string, prefix: string, onlyEmpty: boolean, now = Date.now()) {
  let names: string[] = [];
  try {
    names = fs.readdirSync(folder).filter((name) => name.startsWith(prefix));
  } catch {
    return;
  }
  for (const name of names) {
    const entry = path.join(folder, name);
    try {
      if (now - fs.statSync(entry).mtimeMs < SWEEP_AGE_MS) continue;
      if (onlyEmpty) fs.rmdirSync(entry);
      else fs.rmSync(entry, { recursive: true, force: true });
    } catch {}
  }
}

async function main(required: string, resultFile: string) {
  sweep("/tmp", "claudesaurus-check-", false);
  sweep(statePath(["links"]), "", true);
  let check: HostCheck;
  try {
    check = await ensureVersion(required, {
      installed,
      latest: (current) =>
        checkLatestRelease({
          url: LATEST_RELEASE_URL,
          currentVersion: current,
          cacheFile: path.join(cacheHome(), "update-check.json"),
          checkIntervalMs: 0,
        }),
      install: async (release, current) =>
        (await installUpdate(release, {
          home: runtimeHome(),
          currentVersion: current,
          nodePath: process.execPath,
        })) !== null,
    });
  } catch (error) {
    check = { ok: false, reason: ErrorMessageSchema.parse(error) };
  }
  fs.writeFileSync(resultFile, JSON.stringify(check));
}

const [script, required, resultFile] = process.argv.slice(1);
if (script?.endsWith("host-check.cjs") && required && resultFile) {
  void main(required, resultFile).finally(() => process.exit(0));
}
