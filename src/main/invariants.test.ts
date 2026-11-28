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
import { compareVersions, isSemver } from "./updater";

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

test("Status.blocked_iff_waiting and focused_never_done hold on random traces", () => {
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
        reporter.observe({ type: "turnStarted", sessionId: "s" });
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
        reporter.observe({
          type: "turnEnded",
          sessionId: "s",
          stopReason: reasons[pick(3)] ?? "end_turn",
        });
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
      expect(state === "blocked").toBe(waiting.length > 0);
      if (focused === true) expect(state).not.toBe("done");
    }
  }
});

test("Status.blocked_iff_waiting: a prompt that closes outside a turn leaves the pane idle", () => {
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

test("Shell.shellCommand_reads_back: any variable name reaches the program, and cannot change it", () => {
  for (let seed = 1; seed <= 30; seed += 1) {
    const pick = seeded(seed);
    const name = `N${randomWord(pick).replaceAll("=", "")}`;
    const value = randomWord(pick);
    const script = shellCommand({
      command: "printenv",
      args: [name],
      env: new Map([
        [name, value],
        ["PLAIN", "1"],
      ]),
    });
    expect(runShell(script)).toBe(`${value}\n`);
  }
});

test("Shell: a program whose name looks like an assignment is still the program", () => {
  const script = shellCommand({ command: "A=1", args: [], env: new Map() });
  expect(() => runShell(`${script} 2>&1 | grep -q 'A=1'`)).not.toThrow();
});

const ID_CHARS = [..."aB9-_. +:;/é\t"];

const REGISTRY_ID = /^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$/;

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

test("Registry.registry_id_resolves_to_itself: an id the registry accepts starts that agent", () => {
  for (let seed = 1; seed <= 500; seed += 1) {
    const pick = seeded(seed);
    const id = Array.from({ length: 1 + pick(10) }, () => ID_CHARS[pick(ID_CHARS.length)]).join("");
    if (!REGISTRY_ID.test(id)) continue;
    expect(resolveAgentId(id)).toBe(id);
  }
  expect(resolveAgentId("Foo-ACP")).toBe("Foo-ACP");
  expect(resolveAgentId(" CODEX-ACP ")).toBe("codex-acp");
});

test("Registry.statusApp_ok: the program name always matches APP_PATTERN", () => {
  for (let seed = 1; seed <= 500; seed += 1) {
    const pick = seeded(seed);
    const id = Array.from({ length: pick(40) }, () => ID_CHARS[pick(ID_CHARS.length)]).join("");
    expect(statusApp(id)).toMatch(/^[A-Za-z0-9_.+-]{1,32}$/);
  }
});

function randomVersion(pick: ReturnType<typeof seeded>) {
  const part = () =>
    pick(4) === 0 ? "0" : `${1 + pick(12)}${pick(3) === 0 ? "0".repeat(pick(18)) : ""}`;
  return `${part()}.${part()}.${part()}`;
}

test("Version.equal_means_same: versions compare equal only when they are the same", () => {
  expect(isSemver("1.02.0")).toBe(false);
  for (let seed = 1; seed <= 1000; seed += 1) {
    const pick = seeded(seed);
    const a = randomVersion(pick);
    const b = pick(4) === 0 ? a : randomVersion(pick);
    expect(isSemver(a)).toBe(true);
    expect(compareVersions(a, b) === 0).toBe(a === b);
    expect(Math.sign(compareVersions(a, b)) + Math.sign(compareVersions(b, a))).toBe(0);
  }
});

test("Version: parts past 2^53 still compare by value", () => {
  expect(compareVersions("9007199254740993.0.0", "9007199254740992.0.0")).toBeGreaterThan(0);
  expect(compareVersions("10.0.0", "9.0.0")).toBeGreaterThan(0);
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
