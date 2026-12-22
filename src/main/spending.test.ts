import { appendFile, mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { expect, test } from "vitest";
import type { Provider } from "../shared/spending";
import { readUsage, resetSpendingCacheForTest, spending, summarize } from "./spending";

const now = new Date(2026, 5, 7, 12);
const timestamp = now.toISOString();

async function parse(provider: Provider, lines: object[]) {
  const dir = await mkdtemp(join(tmpdir(), "usage-"));
  try {
    const path = join(dir, "session.jsonl");
    await writeFile(path, `${lines.map((l) => JSON.stringify({ timestamp, ...l })).join("\n")}\n{`);
    return await readUsage(path, provider);
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
}

test("Claude messages count once across logs, split category costs, and use reported costs", async () => {
  const line = {
    type: "assistant",
    cwd: "/repo",
    sessionId: "sess-1",
    message: {
      id: "abc",
      model: "claude-sonnet-4-6",
      usage: {
        input_tokens: 100,
        cache_read_input_tokens: 200,
        cache_creation_input_tokens: 50,
        output_tokens: 40,
      },
    },
  };
  const entries = await parse("claude", [
    line,
    line,
    {
      ...line,
      cwd: "/other",
      sessionId: "sess-2",
      message: { ...line.message, id: "other" },
      costUSD: 0.21,
    },
  ]);
  const report = summarize({ days: 0, folder: true }, now, "/repo", entries);
  const values = report.buckets[0]?.rows[0]?.values;
  expect(values?.tokens).toBe(390);
  expect(values?.cost).toBeCloseTo((300 + 60 + 187.5 + 600) / 1e6, 9);
  expect(values?.inputCost).toBeCloseTo(300 / 1e6, 9);
  expect(values?.readCost).toBeCloseTo(60 / 1e6, 9);
  expect(values?.writeCost).toBeCloseTo(187.5 / 1e6, 9);
  expect(values?.outputCost).toBeCloseTo(600 / 1e6, 9);
  expect(report.sessions).toBe(1);
  expect(report.providerSessions).toEqual([{ provider: "claude", sessions: 1 }]);
  expect(entries[1]?.values.cost).toBe(0.21);
});

test("estimates Opus 5.6 usage when Claude omits the cost", async () => {
  const [entry] = await parse("claude", [
    {
      type: "assistant",
      message: {
        id: "opus",
        model: "claude-opus-5-6",
        usage: {
          input_tokens: 1000,
          output_tokens: 200,
          cache_read_input_tokens: 10000,
          cache_creation_input_tokens: 1000,
        },
      },
    },
  ]);
  expect(entry?.values.cost).toBeCloseTo(0.015, 9);
});

test("Codex removes repeated and inherited events, cached input and reasoning count once", async () => {
  const start = now.getTime() - 5000;
  const count = {
    type: "event_msg",
    payload: {
      type: "token_count",
      info: {
        last_token_usage: {
          input_tokens: 1000,
          cached_input_tokens: 700,
          output_tokens: 300,
          reasoning_output_tokens: 200,
        },
      },
    },
  };
  const entries = await parse("codex", [
    {
      type: "session_meta",
      timestamp: new Date(start).toISOString(),
      payload: { id: "codex-1", cwd: "/repo", forked_from_id: "parent" },
    },
    { type: "turn_context", payload: { model: "gpt-6.3-astra" } },
    {
      ...count,
      timestamp: new Date(start + 20).toISOString(),
      payload: { type: "token_count", info: { last_token_usage: { input_tokens: 1 } } },
    },
    count,
    count,
  ]);
  expect(entries).toHaveLength(1);
  expect(entries[0]?.values).toMatchObject({
    tokens: 1300,
    input: 300,
    read: 700,
    output: 300,
    reasoning: 200,
  });
  expect(entries[0]?.values.cost).toBeCloseTo((2400 + 280 + 12000) / 1e6, 9);
});

test("Grok turn_completed parses modelUsage and costUsdTicks", async () => {
  const entries = await parse("grok", [
    {
      params: {
        sessionId: "grok-s1",
        _meta: { agentTimestampMs: now.getTime() },
        update: {
          sessionUpdate: "turn_completed",
          prompt_id: "p1",
          usage: {
            inputTokens: 1000,
            cachedReadTokens: 400,
            outputTokens: 200,
            reasoningTokens: 50,
            costUsdTicks: 250000000,
            modelUsage: {
              "grok-4": {
                inputTokens: 1000,
                cachedReadTokens: 400,
                outputTokens: 200,
                reasoningTokens: 50,
                costUsdTicks: 250000000,
              },
            },
          },
        },
      },
    },
  ]);
  expect(entries).toHaveLength(1);
  expect(entries[0]?.model).toBe("grok-4");
  expect(entries[0]?.values).toMatchObject({
    input: 600,
    read: 400,
    output: 200,
    reasoning: 50,
    tokens: 1200,
    cost: 0.025,
  });
});

test("rolling hours and local calendar days include unpriced tokens and exclude future records", async () => {
  const line = { type: "assistant", message: { model: "new-model", usage: { input_tokens: 100 } } };
  const entries = await parse(
    "claude",
    [-25, -15, 0, 1].map((h) => ({
      ...line,
      timestamp: new Date(now.getTime() + h * 3600000).toISOString(),
    })),
  );
  const view = (days: 0 | 1 | 7) => summarize({ days, folder: false }, now, "", entries).buckets;
  expect(view(0)[0]?.rows[0]?.values).toMatchObject({
    unpriced: 100,
    unpricedRecords: 1,
    tokens: 100,
    cost: 0,
  });
  expect(view(1)).toHaveLength(24);
  expect(view(1).flatMap((b) => b.rows)).toHaveLength(2);
  expect(view(7).at(-2)?.rows[0]?.values.tokens).toBe(200);
});

test("incremental resume picks up appended usage lines without losing earlier records", async () => {
  const dir = await mkdtemp(join(tmpdir(), "usage-inc-"));
  const prevClaude = process.env.CLAUDE_CONFIG_DIR;
  const prevCodex = process.env.CODEX_HOME;
  const prevGrok = process.env.GROK_HOME;
  const prevCache = process.env.XDG_CACHE_HOME;
  try {
    const claudeDir = join(dir, "claude");
    const projectDir = join(claudeDir, "projects", "proj-a");
    await import("node:fs/promises").then((fs) => fs.mkdir(projectDir, { recursive: true }));
    process.env.CLAUDE_CONFIG_DIR = claudeDir;
    process.env.CODEX_HOME = join(dir, "codex");
    process.env.GROK_HOME = join(dir, "grok");
    process.env.XDG_CACHE_HOME = join(dir, "cache");
    resetSpendingCacheForTest();

    const file = join(projectDir, "s1.jsonl");
    const ts = new Date().toISOString();
    const row1 = JSON.stringify({
      timestamp: ts,
      type: "assistant",
      sessionId: "s1",
      message: {
        id: "m1",
        model: "claude-sonnet-4-6",
        usage: { input_tokens: 100, output_tokens: 20 },
      },
    });
    await writeFile(file, `${row1}\n`);
    const r1 = await spending({ days: 7, folder: false, force: true }, "");
    const t1 = r1.buckets.flatMap((b) => b.rows).reduce((n, r) => n + r.values.tokens, 0);
    expect(t1).toBe(120);

    const row2 = JSON.stringify({
      timestamp: ts,
      type: "assistant",
      sessionId: "s1",
      message: {
        id: "m2",
        model: "claude-sonnet-4-6",
        usage: { input_tokens: 200, output_tokens: 30 },
      },
    });
    await appendFile(file, `${row2}\n`);
    const r2 = await spending({ days: 7, folder: false, force: true }, "");
    const t2 = r2.buckets.flatMap((b) => b.rows).reduce((n, r) => n + r.values.tokens, 0);
    expect(t2).toBe(350);
  } finally {
    resetSpendingCacheForTest();
    if (prevClaude === undefined) delete process.env.CLAUDE_CONFIG_DIR;
    else process.env.CLAUDE_CONFIG_DIR = prevClaude;
    if (prevCodex === undefined) delete process.env.CODEX_HOME;
    else process.env.CODEX_HOME = prevCodex;
    if (prevGrok === undefined) delete process.env.GROK_HOME;
    else process.env.GROK_HOME = prevGrok;
    if (prevCache === undefined) delete process.env.XDG_CACHE_HOME;
    else process.env.XDG_CACHE_HOME = prevCache;
    await rm(dir, { recursive: true, force: true });
  }
});
