import fs from "node:fs";
import path from "node:path";
import { z } from "zod";
import type { Connector, ConnectorState } from "../shared/protocol";
import type { Release } from "./launch";
import {
  agentName,
  CLAUDE_ID,
  currentTarget,
  isSupported,
  loadRegistry,
  pickDistribution,
  type RegistryAgent,
  RegistryAgentSchema,
  SUPPORTED_IDS,
  unsupportedAgent,
} from "./registry";
import { acquireLock, compareVersions, isSemver } from "./updater";
import { cacheHome, ErrorMessageSchema, writeAtomic } from "./util";

const CODEX = "codex-acp";
const CHECK_INTERVAL = 30 * 60_000;
const Version = z.string().refine(isSemver);
const Installed = z.object({ entry: RegistryAgentSchema, cli: Version.nullable() });

async function latestCli() {
  const response = await fetch("https://registry.npmjs.org/@openai%2fcodex/latest", {
    signal: AbortSignal.timeout(8000),
  });
  if (!response.ok) throw new Error(`HTTP ${response.status}`);
  return z.object({ version: Version }).parse(await response.json()).version;
}

function comparableVersion(entry: RegistryAgent) {
  return entry.id === "cursor" ? entry.version.replace(/\.0(?=\d)/g, ".") : entry.version;
}

function newer(current: Release, candidate?: RegistryAgent, cli?: string | null): Release {
  const entry =
    candidate && compareVersions(comparableVersion(candidate), comparableVersion(current.entry)) > 0
      ? candidate
      : current.entry;
  const upgradeCli =
    entry.id === CODEX && cli && (!current.cli || compareVersions(cli, current.cli) > 0);
  return { entry, cli: upgradeCli ? cli : current.cli };
}

function changes(before: Release, after: Release) {
  const result: string[] = [];
  if (before.entry.version !== after.entry.version)
    result.push(`${before.entry.version} → ${after.entry.version}`);
  if (before.cli !== after.cli && after.cli)
    result.push(`CLI ${before.cli ? `${before.cli} → ` : ""}${after.cli}`);
  return result;
}

export function createConnectors(options: {
  bundledVersion: string;
  notify(state: ConnectorState): void;
  verify(release: Release): Promise<void>;
  home?: string;
  registry?: (allowCached: boolean) => Promise<RegistryAgent[]>;
  latestCli?: () => Promise<string>;
}) {
  const home = options.home ?? cacheHome();
  const folder = path.join(home, "connectors", currentTarget() ?? "other");
  const file = (id: string) => path.join(folder, `${id}.json`);
  const bundled: RegistryAgent = {
    id: CLAUDE_ID,
    name: "Claude",
    version: options.bundledVersion,
    distribution: {},
  };
  const registry = options.registry ?? ((allowCached) => loadRegistry(home, allowCached));
  const codexVersion = options.latestCli ?? latestCli;
  const managed = !process.env.CODEX_PATH;
  let active: Release | undefined;
  let entries: RegistryAgent[] = [];
  let cli: string | undefined;
  let updatingAll = false;
  let checking = false;
  let problem: string | null = null;
  let timer: ReturnType<typeof setInterval> | undefined;
  const installing = new Set<string>();
  const errors = new Map<string, string>();

  function installed(id: string): Release | undefined {
    try {
      const saved = Installed.parse(JSON.parse(fs.readFileSync(file(id), "utf8")));
      if (saved.entry.id !== id) return;
      if (id === CLAUDE_ID && compareVersions(saved.entry.version, bundled.version) <= 0)
        return { entry: bundled, cli: null };
      if (pickDistribution(saved.entry, currentTarget())) return saved;
    } catch {}
    return;
  }

  function plan(id: string) {
    const running = active?.entry.id === id ? active : undefined;
    const saved = installed(id) ?? running;
    if (!saved) return;
    const current = running ?? saved;
    const candidate = entries.find(
      (entry) => entry.id === id && pickDistribution(entry, currentTarget()),
    );
    const target = newer(saved, candidate, managed ? cli : undefined);
    const pending = changes(saved, target).length > 0;
    const diff = changes(current, target);
    const error = pending ? errors.get(id) : undefined;
    let status: Connector["status"] = diff.length ? "reconnect" : "current";
    if (pending) status = error ? "failed" : "available";
    if (installing.has(id)) status = "installing";
    const connector: Connector = {
      id,
      name: agentName(id, current.entry),
      version: current.entry.version,
      cli: managed ? current.cli : null,
      changes: diff,
      status,
      problem: error,
    };
    return { connector, target };
  }

  function state(): ConnectorState {
    const connectors = SUPPORTED_IDS.flatMap((id) => {
      const planned = plan(id);
      return planned ? [planned.connector] : [];
    });
    return { connectors, checking, updatingAll, problem };
  }
  const notify = () => options.notify(state());

  async function check() {
    if (checking || updatingAll) return;
    checking = true;
    notify();
    const checkCli = managed && (active?.entry.id === CODEX || installed(CODEX));
    const [index, npm] = await Promise.allSettled([
      registry(false),
      checkCli ? codexVersion() : undefined,
    ]);
    const failed: string[] = [];
    if (index.status === "fulfilled") entries = index.value;
    else failed.push("connector registry");
    if (npm.status === "fulfilled") cli = npm.value;
    else failed.push("Codex CLI");
    problem = failed.length ? `Could not check ${failed.join(" or ")}. Try again later.` : null;
    checking = false;
    notify();
  }

  async function update(id: string) {
    if (!isSupported(id) || installing.has(id)) return false;
    const planned = plan(id);
    if (!planned || planned.connector.status === "current") return false;
    if (planned.connector.status === "reconnect") return true;
    const lock = `${file(id)}.lock`;
    errors.delete(id);
    installing.add(id);
    notify();
    try {
      fs.mkdirSync(folder, { recursive: true });
      if (!acquireLock(lock, Date.now()))
        throw new Error("Another pane is updating this connector. Try again shortly.");
      try {
        await options.verify(planned.target);
        writeAtomic(file(id), JSON.stringify(planned.target));
      } finally {
        fs.rmSync(lock, { force: true });
      }
      return true;
    } catch (error) {
      errors.set(id, ErrorMessageSchema.parse(error));
      return false;
    } finally {
      installing.delete(id);
      notify();
    }
  }

  return {
    state,
    check,
    needsReconnect(id: string) {
      const saved = installed(id);
      return active?.entry.id === id && saved && changes(active, saved).length > 0;
    },
    async resolve(id: string): Promise<Release> {
      if (!isSupported(id)) throw new Error(unsupportedAgent(id));
      const saved = installed(id);
      if (saved) return saved;
      if (id === CLAUDE_ID) return { entry: bundled, cli: null };
      const [index, version] = await Promise.all([
        registry(true),
        id === CODEX && managed ? codexVersion().catch(() => null) : null,
      ]);
      const entry = index.find((agent) => agent.id === id);
      if (!entry) throw new Error(`The ACP registry no longer lists ${agentName(id, null)}.`);
      return { entry, cli: version };
    },
    connected(release: Release) {
      active = release;
      const id = release.entry.id;
      if (!installed(id)) {
        try {
          writeAtomic(file(id), JSON.stringify(release));
        } catch {}
      }
      if (!timer) {
        timer = setInterval(check, CHECK_INTERVAL);
        timer.unref();
      }
      if (checking) notify();
      return check();
    },
    stop() {
      clearInterval(timer);
    },
    update(id: string) {
      return updatingAll ? Promise.resolve(false) : update(id);
    },
    async updateAll(checkApp?: () => Promise<void> | undefined) {
      if (checking || updatingAll || installing.size) return;
      updatingAll = true;
      notify();
      try {
        const pending = state().connectors.filter(
          (item) => item.status === "available" || item.status === "failed",
        );
        await Promise.all([checkApp?.(), ...pending.map((item) => update(item.id))]);
        return state().connectors.filter((item) => item.status === "failed");
      } finally {
        updatingAll = false;
        notify();
      }
    },
  };
}
