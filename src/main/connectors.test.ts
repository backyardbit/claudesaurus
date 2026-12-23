import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { verifyLaunch } from "./agent";
import { createConnectors } from "./connectors";
import { prepareLaunch } from "./launch";
import { currentTarget } from "./registry";

const claude = { nodePath: "node", adapterEntry: "builtin.js", version: "0.110.0" };
const codex = {
  id: "codex-acp",
  name: "Codex",
  version: "2.14.0",
  distribution: { npx: { package: "@agentclientprotocol/codex-acp@2.14.0" } },
};
let home: string;
const panes: ReturnType<typeof createConnectors>[] = [];

beforeEach(() => {
  home = fs.mkdtempSync(path.join(os.tmpdir(), "connector-test-"));
  vi.stubEnv("CODEX_PATH", undefined);
});

afterEach(() => {
  for (const pane of panes.splice(0)) pane.stop();
  fs.rmSync(home, { recursive: true, force: true });
  vi.unstubAllEnvs();
});

function pane(overrides: Partial<Parameters<typeof createConnectors>[0]> = {}) {
  const manager = createConnectors({
    home,
    bundledVersion: claude.version,
    notify() {},
    verify: async () => {},
    registry: async () => [codex],
    latestCli: async () => "0.177.3",
    ...overrides,
  });
  panes.push(manager);
  return manager;
}

test("a CLI-only upgrade reaches new Codex panes and prompts existing ones to reconnect", async () => {
  const first = pane();
  const second = pane();
  const old = { entry: codex, cli: "0.176.1" };
  await first.connected(old);
  await second.connected(await second.resolve(codex.id));
  expect(first.state().connectors).toMatchObject([
    { status: "available", changes: ["CLI 0.176.1 → 0.177.3"] },
  ]);
  expect(await first.update(codex.id)).toBe(true);
  expect(second.state().connectors[0]?.status).toBe("reconnect");
  const fresh = pane();
  const release = await fresh.resolve(codex.id);
  const { launch } = await prepareLaunch(release, claude, () => {});
  expect(launch.args).toContain("@openai/codex@0.177.3");
  expect(launch.env.get("CODEX_PATH")).toBe("codex");
  await first.connected(release);
  expect(first.state().connectors[0]?.status).toBe("current");
});

test("two panes cannot install over one another and a failed handshake leaves the old version usable", async () => {
  let rejectCheck: (error: Error) => void = () => {};
  const first = pane({
    verify: () =>
      new Promise((_, reject) => {
        rejectCheck = reject;
      }),
  });
  const second = pane();
  await first.connected({ entry: codex, cli: "0.176.1" });
  await second.check();
  const result = first.update(codex.id);
  expect(first.state().connectors[0]?.status).toBe("installing");
  expect(await second.update(codex.id)).toBe(false);
  rejectCheck(new Error("Could not initialize"));
  expect(await result).toBe(false);
  expect(first.state().connectors[0]).toMatchObject({
    status: "failed",
    problem: "Could not initialize",
  });
  expect((await pane().resolve(codex.id)).cli).toBe("0.176.1");
  expect(await second.update(codex.id)).toBe(true);
  expect((await pane().resolve(codex.id)).cli).toBe("0.177.3");
});

test("Claude starts bundled, updates independently, and defers to a newer bundle", async () => {
  const entry = {
    id: "claude-acp",
    name: "Claude",
    version: "0.117.1",
    distribution: { npx: { package: "@agentclientprotocol/claude-agent-acp@0.117.1" } },
  };
  const app = pane({ registry: async () => [entry, codex] });
  const bundled = await app.resolve(entry.id);
  expect((await prepareLaunch(bundled, claude, () => {})).launch.args).toEqual(["builtin.js"]);
  await app.connected(bundled);
  expect(app.state().connectors.map((item) => item.id)).toEqual([entry.id]);
  expect(await app.update(entry.id)).toBe(true);
  expect((await pane().resolve(entry.id)).entry.version).toBe("0.117.1");
  expect((await pane({ bundledVersion: "0.119.0" }).resolve(entry.id)).entry.version).toBe(
    "0.119.0",
  );
});

test("registry outages leave CLI checks working and never downgrade the adapter", async () => {
  const app = pane({
    registry: async () => {
      throw new Error("offline");
    },
  });
  await app.connected({ entry: { ...codex, version: "2.16.0" }, cli: "0.176.1" });
  expect(app.state().problem).toContain("registry");
  expect(await app.update(codex.id)).toBe(true);
  const second = pane();
  await second.check();
  expect(second.state().connectors[0]).toMatchObject({ version: "2.16.0", status: "current" });
});

test("Cursor updates across zero-padded calendar dates", async () => {
  const cursor = {
    id: "cursor",
    name: "Cursor",
    version: "2026.12.10",
    distribution: {
      binary: { [currentTarget() ?? "other"]: { archive: "cursor.tar.gz", cmd: "cursor" } },
    },
  };
  const app = pane({ registry: async () => [{ ...cursor, version: "2027.01.02" }] });
  await app.connected({ entry: cursor, cli: null });
  expect(app.state().connectors[0]?.changes).toEqual(["2026.12.10 → 2027.01.02"]);
});

test("a custom Codex executable stays outside managed CLI updates", async () => {
  vi.stubEnv("CODEX_PATH", "/custom/codex");
  const app = pane();
  await app.connected(await app.resolve(codex.id));
  expect(app.state().connectors[0]).toMatchObject({ status: "current", cli: null });
});

test("the update probe requires an ACP handshake", async () => {
  const launch = {
    command: process.execPath,
    args: [path.resolve("test/fixtures/questionAgent.mjs")],
    env: new Map(),
  };
  await verifyLaunch(launch, process.env);
  await expect(
    verifyLaunch({ ...launch, args: ["-e", "process.exit(1)"] }, process.env),
  ).rejects.toThrow();
});

test("update all waits for the app, saves successes and retries only failed connectors", async () => {
  const entry = {
    id: "claude-acp",
    name: "Claude",
    version: "0.117.1",
    distribution: { npx: { package: "@agentclientprotocol/claude-agent-acp@0.117.1" } },
  };
  const verified: string[] = [];
  let fail = true;
  const app = pane({
    registry: async () => [entry, codex],
    verify: async ({ entry }) => {
      verified.push(entry.id);
      if (fail && entry.id === codex.id) throw new Error("offline");
    },
  });
  await app.connected(await app.resolve(entry.id));
  await app.connected({ entry: codex, cli: "0.176.1" });
  let finish = () => {};
  const download = new Promise<void>((resolve) => {
    finish = resolve;
  });
  const batch = app.updateAll(() => download);
  expect(await app.updateAll()).toBeUndefined();
  expect(await app.update(codex.id)).toBe(false);
  expect(app.state().updatingAll).toBe(true);
  finish();
  expect(await batch).toMatchObject([{ id: codex.id, problem: "offline" }]);
  expect((await pane().resolve(entry.id)).entry.version).toBe(entry.version);
  fail = false;
  expect(await app.updateAll()).toEqual([]);
  expect(app.needsReconnect(codex.id)).toBe(true);
  expect((await pane().resolve(codex.id)).cli).toBe("0.177.3");
  expect(verified).toEqual([entry.id, codex.id, codex.id]);
  expect(app.state().updatingAll).toBe(false);
});
