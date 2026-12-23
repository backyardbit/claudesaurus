import { execFile, spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { pipeline } from "node:stream/promises";
import { promisify } from "node:util";
import { z } from "zod";
import {
  compareVersions,
  electronIntact,
  isRuntimeReady,
  isSemver,
  latestInstalledVersion,
  PNPM,
  pruneOldVersions,
  runtimeHome,
} from "../../bin/runtime.mjs";
import { verifySha256 } from "./install";
import { besideNode, cacheHome, writeAtomic } from "./util";

export { compareVersions, isSemver, latestInstalledVersion };

const run = promisify(execFile);
export const LATEST_RELEASE_URL =
  "https://api.github.com/repos/backyardbit/claudesaurus/releases/latest";
const POLL_INTERVAL_MS = 60_000;
const CHECK_INTERVAL_MS = 10 * 60 * 1000;
const CHECK_TIMEOUT_MS = 8000;
const STALE_LOCK_MS = 15 * 60 * 1000;

export type ReadyUpdate = { version: string; root: string };
type ReleaseInfo = { version: string; url: string; sha256: string | null };

const GithubReleaseSchema = z.object({
  tag_name: z.string(),
  draft: z.boolean().optional(),
  prerelease: z.boolean().optional(),
  assets: z.array(
    z.object({
      name: z.string(),
      browser_download_url: z.string(),
      digest: z.string().nullable().optional(),
    }),
  ),
});

const UpdateCacheSchema = z.object({
  checkedAt: z.number(),
  etag: z.string().nullable(),
  release: z
    .object({
      version: z.string().refine(isSemver),
      url: z.string(),
      sha256: z.string().nullable(),
    })
    .nullable(),
});

const ErrorCodeSchema = z.object({ code: z.string() });

export function parseLatestRelease(json: string): ReleaseInfo | null {
  try {
    const parsed = GithubReleaseSchema.safeParse(JSON.parse(json));
    if (!parsed.success || parsed.data.draft || parsed.data.prerelease) return null;
    const version = parsed.data.tag_name.replace(/^v/, "");
    if (!isSemver(version)) return null;
    const asset = parsed.data.assets.find((c) => c.name === `claudesaurus-${version}.tar.gz`);
    if (!asset) return null;
    const sha256 = asset.digest?.startsWith("sha256:") ? asset.digest.slice(7) : null;
    return { version, url: asset.browser_download_url, sha256 };
  } catch {
    return null;
  }
}

function readCache(file: string) {
  try {
    const parsed = UpdateCacheSchema.safeParse(JSON.parse(fs.readFileSync(file, "utf8")));
    return parsed.success ? parsed.data : null;
  } catch {
    return null;
  }
}

function writeCache(file: string, cache: z.infer<typeof UpdateCacheSchema>) {
  try {
    writeAtomic(file, `${JSON.stringify(cache, null, 2)}\n`);
  } catch {}
}

export async function checkLatestRelease(options: {
  url: string;
  currentVersion: string;
  cacheFile: string;
  checkIntervalMs?: number;
  now?: () => number;
  signal?: AbortSignal;
  fetchFn?: typeof fetch;
}): Promise<ReleaseInfo | null> {
  const now = options.now ? options.now() : Date.now();
  const cached = readCache(options.cacheFile);
  if (cached && now - cached.checkedAt < (options.checkIntervalMs ?? CHECK_INTERVAL_MS)) {
    return cached.release;
  }
  const headers = new Headers({
    Accept: "application/vnd.github+json",
    "User-Agent": `claudesaurus/${options.currentVersion}`,
  });
  if (cached?.etag) headers.set("If-None-Match", cached.etag);
  const timeout = AbortSignal.timeout(CHECK_TIMEOUT_MS);
  const signal = options.signal ? AbortSignal.any([options.signal, timeout]) : timeout;
  try {
    const response = await (options.fetchFn ?? fetch)(options.url, { headers, signal });
    if (response.status === 304 && cached) {
      writeCache(options.cacheFile, { ...cached, checkedAt: now });
      return cached.release;
    }
    if (!response.ok) return cached?.release ?? null;
    const release = parseLatestRelease(await response.text());
    writeCache(options.cacheFile, { checkedAt: now, etag: response.headers.get("etag"), release });
    return release;
  } catch {
    return cached?.release ?? null;
  }
}

function isProcessAlive(pid: number) {
  if (!Number.isInteger(pid) || pid <= 0) return false;
  try {
    process.kill(pid, 0);
    return true;
  } catch (error) {
    return ErrorCodeSchema.safeParse(error).data?.code === "EPERM";
  }
}

export function acquireLock(lockFile: string, now: number) {
  const tryCreate = () => {
    const fd = fs.openSync(lockFile, "wx");
    try {
      fs.writeFileSync(fd, `${process.pid}\n`);
    } finally {
      fs.closeSync(fd);
    }
  };
  try {
    tryCreate();
    return true;
  } catch (error) {
    if (ErrorCodeSchema.safeParse(error).data?.code !== "EEXIST") return false;
  }
  try {
    const stat = fs.statSync(lockFile);
    const owner = Number.parseInt(fs.readFileSync(lockFile, "utf8").trim(), 10);
    if (now - stat.mtimeMs < STALE_LOCK_MS && isProcessAlive(owner)) return false;
    fs.rmSync(lockFile, { force: true });
    tryCreate();
    return true;
  } catch {
    return false;
  }
}

function installRuntimeDependencies(staging: string, nodePath: string, signal?: AbortSignal) {
  const temporary = path.join(staging, ".tmp");
  fs.mkdirSync(temporary, { recursive: true });
  return new Promise<void>((resolve, reject) => {
    const child = spawn(
      besideNode(nodePath, "npx"),
      [
        "--yes",
        `--package=${PNPM}`,
        "pnpm",
        "install",
        "--prod",
        "--frozen-lockfile",
        "--config.side-effects-cache=false",
      ],
      {
        cwd: staging,
        stdio: "ignore",
        signal,
        env: {
          ...process.env,
          TMPDIR: temporary,
          PATH: `${path.dirname(nodePath)}${path.delimiter}${process.env.PATH ?? ""}`,
        },
      },
    );
    child.on("error", reject);
    child.on("exit", (code) =>
      code === 0 ? resolve() : reject(new Error(`pnpm exited with status ${code}`)),
    );
  }).finally(() => fs.rmSync(temporary, { recursive: true, force: true }));
}

export async function installUpdate(
  release: ReleaseInfo,
  options: {
    home: string;
    currentVersion: string;
    nodePath: string;
    signal?: AbortSignal;
    now?: () => number;
    fetchFn?: typeof fetch;
    installDependencies?: (
      staging: string,
      nodePath: string,
      signal?: AbortSignal,
    ) => Promise<void>;
    checkRuntime?: (root: string) => boolean;
  },
): Promise<ReadyUpdate | null> {
  const checkRuntime = options.checkRuntime ?? electronIntact;
  const ready = path.join(options.home, release.version);
  if (isRuntimeReady(ready, checkRuntime)) return { version: release.version, root: ready };

  fs.mkdirSync(options.home, { recursive: true });
  const now = options.now ? options.now() : Date.now();
  const lockFile = path.join(options.home, `${release.version}.lock`);
  if (!acquireLock(lockFile, now)) return null;

  const staging = `${ready}.setup-${process.pid}`;
  const archive = `${staging}.tar.gz`;
  try {
    if (isRuntimeReady(ready, checkRuntime)) return { version: release.version, root: ready };
    fs.rmSync(staging, { recursive: true, force: true });
    fs.rmSync(archive, { force: true });

    const response = await (options.fetchFn ?? fetch)(release.url, { signal: options.signal });
    if (!response.ok || !response.body) {
      throw new Error(`HTTP ${response.status} from ${release.url}`);
    }
    await pipeline(response.body, fs.createWriteStream(archive), { signal: options.signal });
    if (release.sha256) await verifySha256(archive, release.sha256);

    fs.mkdirSync(staging, { recursive: true });
    await run("tar", ["-xzf", archive, "--strip-components=1", "-C", staging]);

    const pkg = z
      .object({ version: z.string() })
      .safeParse(JSON.parse(fs.readFileSync(path.join(staging, "package.json"), "utf8")));
    if (!pkg.success || pkg.data.version !== release.version) {
      throw new Error(`Archive package.json version does not match ${release.version}.`);
    }
    if (!fs.existsSync(path.join(staging, "dist", "main.cjs"))) {
      throw new Error(`Archive for ${release.version} is missing dist/main.cjs.`);
    }

    await (options.installDependencies ?? installRuntimeDependencies)(
      staging,
      options.nodePath,
      options.signal,
    );
    if (!isRuntimeReady(staging, checkRuntime)) {
      throw new Error(`Installed runtime for ${release.version} failed verification.`);
    }
    try {
      fs.renameSync(staging, ready);
    } catch (error) {
      if (!isRuntimeReady(ready, checkRuntime)) throw error;
    }

    pruneOldVersions(options.home, options.currentVersion, now, STALE_LOCK_MS);
    return { version: release.version, root: ready };
  } finally {
    fs.rmSync(archive, { force: true });
    fs.rmSync(staging, { recursive: true, force: true });
    fs.rmSync(lockFile, { force: true });
  }
}

export function startAutoUpdater(options: {
  currentVersion: string;
  nodePath: string;
  onUpdateReady(update: ReadyUpdate): void;
  readyFile?: string;
  releaseUrl?: string;
  home?: string;
  cacheFile?: string;
  initialDelayMs?: number;
  pollIntervalMs?: number;
  checkIntervalMs?: number;
  now?: () => number;
  fetchFn?: typeof fetch;
  installDependencies?: (staging: string, nodePath: string, signal?: AbortSignal) => Promise<void>;
  checkRuntime?: (root: string) => boolean;
}) {
  const home = options.home ?? runtimeHome();
  const cacheFile = options.cacheFile ?? path.join(cacheHome(), "update-check.json");
  const checkRuntime = options.checkRuntime ?? electronIntact;
  const controller = new AbortController();
  let stopped = false;
  let checking: Promise<void> | undefined;
  let firstCheck = true;
  let notifiedVersion = options.currentVersion;
  let timer: ReturnType<typeof setTimeout> | null = null;

  function notify(update: ReadyUpdate) {
    if (stopped || compareVersions(update.version, notifiedVersion) <= 0) return;
    if (options.readyFile) writeAtomic(options.readyFile, update.version);
    notifiedVersion = update.version;
    options.onUpdateReady(update);
  }

  function schedule(delayMs: number) {
    if (stopped) return;
    if (timer) clearTimeout(timer);
    timer = setTimeout(() => {
      timer = null;
      void check();
    }, delayMs);
    timer.unref();
  }

  function check(force = false) {
    if (stopped || !isSemver(options.currentVersion)) return;
    checking ??= tick(force).finally(() => {
      checking = undefined;
    });
    return checking;
  }

  async function tick(force: boolean) {
    try {
      const existing = latestInstalledVersion(home, notifiedVersion, checkRuntime);
      if (existing) notify(existing);

      const release = await checkLatestRelease({
        url: options.releaseUrl ?? LATEST_RELEASE_URL,
        currentVersion: options.currentVersion,
        cacheFile,
        checkIntervalMs: firstCheck || force ? 0 : options.checkIntervalMs,
        now: options.now,
        signal: controller.signal,
        fetchFn: options.fetchFn,
      });
      if (stopped || !release || compareVersions(release.version, notifiedVersion) <= 0) return;

      const installed = await installUpdate(release, {
        home,
        currentVersion: options.currentVersion,
        nodePath: options.nodePath,
        signal: controller.signal,
        now: options.now,
        fetchFn: options.fetchFn,
        installDependencies: options.installDependencies,
        checkRuntime,
      });
      if (installed) notify(installed);
    } catch {
    } finally {
      firstCheck = false;
      schedule(options.pollIntervalMs ?? POLL_INTERVAL_MS);
    }
  }

  if (isSemver(options.currentVersion)) schedule(options.initialDelayMs ?? 0);

  return {
    checkNow: () => check(true),
    stop() {
      stopped = true;
      if (timer) clearTimeout(timer);
      timer = null;
      controller.abort();
    },
  };
}
