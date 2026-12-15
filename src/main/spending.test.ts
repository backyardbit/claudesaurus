import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { expect, test } from "vitest";
import type { Provider } from "../shared/spending";
import { readUsage, summarize } from "./spending";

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
test("Claude messages count once across logs and use reported costs where available", async () => {
  const line = {
    type: "assistant",
    cwd: "/repo",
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
  const entries = await parse("Claude", [
    line,
    line,
    { ...line, cwd: "/other", message: { ...line.message, id: "other" }, costUSD: 0.21 },
  ]);
  const report = summarize({ days: 0, folder: true }, now, "/repo", entries);
  const values = report.buckets[0]?.rows[0]?.values;
  expect(values?.tokens).toBe(390);
  expect(values?.cost).toBeCloseTo((300 + 60 + 187.5 + 600) / 1e6, 9);
  expect(entries[2]?.values.cost).toBe(0.21);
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
  const entries = await parse("Codex", [
    {
      type: "session_meta",
      timestamp: new Date(start).toISOString(),
      payload: { cwd: "/repo", forked_from_id: "parent" },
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
test("rolling hours and local calendar days include unpriced tokens and exclude future records", async () => {
  const line = { type: "assistant", message: { model: "new-model", usage: { input_tokens: 100 } } };
  const entries = await parse(
    "Claude",
    [-25, -15, 0, 1].map((h) => ({
      ...line,
      timestamp: new Date(now.getTime() + h * 3600000).toISOString(),
    })),
  );
  const view = (days: 0 | 1 | 7) => summarize({ days, folder: false }, now, "", entries).buckets;
  expect(view(0)[0]?.rows[0]?.values).toMatchObject({ unpriced: 100, tokens: 100, cost: 0 });
  expect(view(1)).toHaveLength(24);
  expect(view(1).flatMap((b) => b.rows)).toHaveLength(2);
  expect(view(7).at(-2)?.rows[0]?.values.tokens).toBe(200);
});
