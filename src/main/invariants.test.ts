import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { expect, test } from "vitest";
import type { MainMessage } from "../shared/protocol";
import { shellCommand } from "./agent";
import { resolveAgentId } from "./registry";
import { createResumeReporter, type ResumeState } from "./resume";
import { createStatusReporter, statusApp } from "./status";
import { compareVersions } from "./updater";

function seeded(seed: number) {
  let state = seed;
  return (below: number) => {
    state = (state * 1103515245 + 12345) % 2147483648;
    return Math.floor((state / 2147483648) * below);
  };
}

const agent = { id: "claude-acp", name: "Claude" };

const sessionMessage: MainMessage = {
  type: "session",
  session: {
    sessionId: "s",
    cwd: "/w",
    agent,
    agentVersion: "1",
    features: { resume: true, steer: true, systemPrompt: true, embeddedContext: true },
    configOptions: [],
    loadingHistory: false,
  },
};

function statusState(sequence: string | undefined) {
  return /state=([a-z]+)/.exec(sequence ?? "")?.[1] ?? null;
}

test("Status.waiting_means_blocked and focused_never_done hold on random traces", () => {
  for (let seed = 1; seed <= 300; seed += 1) {
    const pick = seeded(seed);
    const written: string[] = [];
    let clock = 0;
    const reporter = createStatusReporter(
      (sequence) => {
        if (sequence.startsWith("\x1b]7501;")) written.push(sequence);
      },
      () => clock,
    );
    let waiting: string[] = [];
    let focused: boolean | null = null;
    for (let step = 0; step < 40; step += 1) {
      clock += pick(4000);
      const op = pick(9);
      if (op === 0) {
        reporter.observe({ type: "connecting", agent, detail: null });
        waiting = [];
      } else if (op === 1) {
        reporter.observe(sessionMessage);
        waiting = [];
      } else if (op === 2) {
        reporter.observe({ type: "userMessage", text: "go", images: [] });
      } else if (op === 3) {
        reporter.observe({
          type: "update",
          update: { sessionUpdate: "tool_call", toolCallId: "t", title: "Read" },
        });
      } else if (op === 4) {
        const requestId = `r${pick(3)}`;
        if (!waiting.includes(requestId)) waiting = [...waiting, requestId];
        reporter.observe({
          type: "permissionRequest",
          requestId,
          toolCall: { toolCallId: "t", title: "Run" },
          options: [],
        });
      } else if (op === 5) {
        const requestId = `r${pick(3)}`;
        waiting = waiting.filter((id) => id !== requestId);
        reporter.observe({ type: "permissionClosed", requestId });
      } else if (op === 6) {
        const reasons = ["end_turn", "cancelled", "error"] as const;
        reporter.observe({ type: "turnEnded", stopReason: reasons[pick(3)] ?? "end_turn" });
        waiting = [];
      } else if (op === 7) {
        const fatal = pick(2) === 0;
        reporter.observe({ type: "error", fatal, message: "x" });
        if (fatal) waiting = [];
      } else {
        focused = pick(2) === 0;
        reporter.focus(focused);
      }
      const state = statusState(written.at(-1));
      if (waiting.length > 0) expect(state).toBe("blocked");
      if (focused === true) expect(state).not.toBe("done");
    }
  }
});

test.fails("Status.blocked_after_prompt_closed: blocked only while a prompt waits", () => {
  const written: string[] = [];
  const reporter = createStatusReporter((sequence) => written.push(sequence));
  reporter.focus(true);
  reporter.observe(sessionMessage);
  reporter.observe({
    type: "permissionRequest",
    requestId: "r",
    toolCall: { toolCallId: "t", title: "Run" },
    options: [],
  });
  reporter.observe({ type: "permissionClosed", requestId: "r" });
  expect(statusState(written.at(-1))).not.toBe("blocked");
});

const SHELL_CHARS = [..."aZ9_@%+=:,./- '\"\\$`!*?~;|&(){}[]<>#\n\té😀"];

function randomWord(pick: ReturnType<typeof seeded>) {
  return Array.from({ length: pick(6) }, () => SHELL_CHARS[pick(SHELL_CHARS.length)] ?? "").join(
    "",
  );
}

function runShell(script: string) {
  return execFileSync("/bin/sh", ["-c", script], { encoding: "utf8", stdio: "pipe" });
}

test("Shell.shellWords_read_back: the shell reads quoted words back unchanged", () => {
  for (let seed = 1; seed <= 60; seed += 1) {
    const pick = seeded(seed);
    const words = Array.from({ length: 1 + pick(5) }, () => randomWord(pick));
    const script = shellCommand({ command: "printf", args: ["%s\\0", ...words], env: new Map() });
    expect(runShell(script).split("\0").slice(0, -1)).toEqual(words);
  }
});

test("Shell: a variable whose name is an identifier reaches the program unchanged", () => {
  for (let seed = 1; seed <= 30; seed += 1) {
    const value = randomWord(seeded(seed));
    const script = shellCommand({
      command: "/bin/sh",
      args: ["-c", 'printf "%s" "$SIGN_IN_TOKEN"'],
      env: new Map([["SIGN_IN_TOKEN", value]]),
    });
    expect(runShell(script)).toBe(value);
  }
});

test.fails("Shell.env_name_splits_command: a variable name cannot change the command", () => {
  const script = shellCommand({ command: "printf", args: ["ok"], env: new Map([["A B", "x"]]) });
  expect(runShell(script)).toBe("ok");
});

const ID_CHARS = [..."aB9-_. +:;/é\t"];

test("Registry.resolve_idempotent: resolving an agent name twice is resolving it once", () => {
  const names = ["claude", " Codex ", "GROK", "antigravity", "claude-acp", "Foo"];
  for (let seed = 1; seed <= 500; seed += 1) {
    const pick = seeded(seed);
    const name =
      pick(2) === 0
        ? (names[pick(names.length)] ?? "")
        : Array.from({ length: pick(8) }, () => ID_CHARS[pick(ID_CHARS.length)]).join("");
    expect(resolveAgentId(resolveAgentId(name))).toBe(resolveAgentId(name));
  }
});

test.fails("Registry.capital_id_does_not_resolve_to_itself: a registry id resolves to itself", () => {
  expect(resolveAgentId("Foo-ACP")).toBe("Foo-ACP");
});

test("Registry.statusApp_ok: the program name always matches APP_PATTERN", () => {
  for (let seed = 1; seed <= 500; seed += 1) {
    const pick = seeded(seed);
    const id = Array.from({ length: pick(40) }, () => ID_CHARS[pick(ID_CHARS.length)]).join("");
    expect(statusApp(id)).toMatch(/^[A-Za-z0-9_.+-]{1,32}$/);
  }
});

test.fails("Version.leading_zero_compares_equal: versions compare equal only when they are the same", () => {
  expect(compareVersions("1.02.0", "1.2.0")).not.toBe(0);
});

test.fails("Version: parts past 2^53 still compare by value", () => {
  expect(compareVersions("9007199254740993.0.0", "9007199254740992.0.0")).toBeGreaterThan(0);
});

const RESUME_STATES: ResumeState[] = [
  { version: 1, kind: "chat", agentId: "claude-acp", sessionId: null },
  { version: 1, kind: "chat", agentId: "claude-acp", sessionId: "a" },
  { version: 1, kind: "pr", target: "o/r#1" },
];

test("Resume.inv_preserved: a standing record has its file, clears follow records, and time never goes back", () => {
  for (let seed = 1; seed <= 100; seed += 1) {
    const pick = seeded(seed);
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-resume-"));
    const written: string[] = [];
    let clock = 1_800_000_000_000;
    const reporter = createResumeReporter({
      write: (sequence) => written.push(sequence),
      token: "token",
      pid: 4242,
      command: ["/usr/local/bin/claudesaurus"],
      cwd: "/w",
      dir,
      id: "pane",
      now: () => clock,
    });
    const file = path.join(dir, "pane.json");
    let last: ResumeState | null = null;
    for (let step = 0; step < 30; step += 1) {
      clock += (pick(3) - 1) * 4000;
      const op = pick(3);
      if (op === 0) {
        last = RESUME_STATES[pick(RESUME_STATES.length)] ?? null;
        if (last) reporter.update(last);
      } else if (op === 1) {
        reporter.rereport();
      } else {
        reporter.clear();
      }
      const times = written.map((sequence) => Number(/time=(\d+)/.exec(sequence)?.[1]));
      expect(times).toEqual(times.toSorted((a, b) => a - b));
      const clears = written.map((sequence) => sequence.includes("clear=1"));
      clears.forEach((clear, index) => {
        if (clear) expect(clears[index - 1]).toBe(false);
      });
      const standing = written.length > 0 && clears.at(-1) === false;
      if (standing) expect(JSON.parse(fs.readFileSync(file, "utf8"))).toEqual(last);
    }
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
