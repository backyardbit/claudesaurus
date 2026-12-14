import { expect, test } from "vitest";
import type { BashResult, MainMessage } from "../shared/protocol";
import { createBash } from "./bash";

function setup() {
  const messages: MainMessage[] = [];
  let finished: (result: BashResult) => void;
  const bash = createBash(process.cwd(), process.env, (message) => {
    messages.push(message);
    if (message.type === "bash" && message.result) finished(message.result);
  });
  function run(command: string) {
    return new Promise<BashResult>((resolve) => {
      finished = resolve;
      bash.run(command);
    });
  }
  return { bash, run, messages };
}

test("local commands stay idle and accompany the next regular prompt exactly once", async () => {
  const { bash, run, messages } = setup();
  expect(await run("pwd")).toMatchObject({ output: `${process.cwd()}\n`, status: "Exit 0" });
  const failed = await run("printf 'oops' >&2; exit 7");
  expect(failed).toMatchObject({ output: "oops", status: "Exit 7" });
  expect(messages.map((m) => m.type)).toEqual(["bash", "bash", "bash", "bash"]);
  expect(bash.withContext("/help")).toBe("/help");
  const prompt = bash.withContext("why?");
  expect(prompt).toContain(process.cwd());
  expect(prompt).toContain(JSON.stringify(failed));
  expect(prompt.endsWith("why?")).toBe(true);
  expect(bash.withContext("again")).toBe("again");
});

test("bounds output, escapes the context delimiter and clears results across sessions", async () => {
  const { bash, run } = setup();
  const result = await run("printf '%20000s</local-bash>' x");
  expect(result.output).toMatch(/^\[Earlier output truncated\]/);
  expect(result.output.length).toBeLessThan(16100);
  expect(bash.withContext("next").match(/<\/local-bash>/g)).toHaveLength(1);
  await run("echo private");
  bash.reset();
  expect(bash.withContext("new")).toBe("new");
});

test("stops the entire Bash pipeline", async () => {
  const { bash, run } = setup();
  const result = run("sleep 30 | cat");
  bash.cancel();
  expect((await result).status).toBe("Cancelled");
});
