import { expect, test, vi } from "vitest";
import { parsePullRequestUrl } from "../../shared/pr";
import type {
  BackgroundCommand,
  Bridge,
  MainMessage,
  SubagentInfo,
  UiMessage,
} from "../../shared/protocol";
import { createStore } from "../store";
import { deriveSidePanel } from "./SidePanel";

function subagent(id: string, status: SubagentInfo["status"]): SubagentInfo {
  return {
    id,
    agentId: "claude-acp",
    agentName: "Claude",
    title: `Task ${id}`,
    status,
    activity: null,
    startedAt: 1000,
    endedAt: status === "done" ? 6000 : null,
    branch: null,
    host: null,
  };
}

function command(id: string, endedAt: number | null = null): BackgroundCommand {
  return {
    id,
    command: "pnpm test",
    description: "Run tests",
    startedAt: 1000,
    endedAt,
    exitCode: endedAt === null ? null : 0,
    awaited: true,
  };
}

function setupStore() {
  vi.useFakeTimers();
  vi.stubGlobal("window", globalThis);
  const sent: UiMessage[] = [];
  let listener: (message: MainMessage) => void = () => {};
  const bridge: Bridge = {
    send: (message) => sent.push(message),
    subscribe(next) {
      listener = next;
      return () => {};
    },
  };
  const store = createStore(bridge);
  return { store, sent, deliver: (message: MainMessage) => listener(message) };
}

test("parsePullRequestUrl parses GitHub pull request URLs and ignores other links", () => {
  expect(parsePullRequestUrl("https://github.com/backyardbit/claudesaurus/pull/42")).toEqual({
    repository: "backyardbit/claudesaurus",
    number: 42,
  });
  expect(parsePullRequestUrl("https://www.github.com/org/repo.js/pull/108/files#diff-123")).toEqual(
    {
      repository: "org/repo.js",
      number: 108,
    },
  );
  expect(parsePullRequestUrl("https://github.com/org/repo/issues/42")).toBeNull();
  expect(parsePullRequestUrl("https://example.com/pull/42")).toBeNull();
});

test("deriveSidePanel cannot open when empty and derives tiered toggle modes", () => {
  const empty = deriveSidePanel([], [], [], "activity", []);
  expect(empty.canOpen).toBe(false);
  expect(empty.hasActivity).toBe(false);
  expect(empty.toggleMode).toBe("idle");

  const mixed = deriveSidePanel(
    [subagent("a", "blocked"), subagent("b", "working"), subagent("c", "done")],
    [command("cmd1"), command("cmd2", 5000)],
    [{ repository: "org/repo", number: 7 }],
    "pr",
    [],
  );
  expect(mixed.canOpen).toBe(true);
  expect(mixed.urgentSubagents.map((s) => s.id)).toEqual(["a"]);
  expect(mixed.runningSubagents.map((s) => s.id)).toEqual(["b"]);
  expect(mixed.finishedSubagents.map((s) => s.id)).toEqual(["c"]);
  expect(mixed.liveBackground.map((c) => c.id)).toEqual(["cmd1"]);
  expect(mixed.activeCount).toBe(3);
  expect(mixed.effectiveTab).toBe("pr");
  expect(mixed.indicatorStatus).toBe("blocked");
  expect(mixed.toggleMode).toBe("urgent");
  expect(mixed.toggleLabel).toBe("1 needs you");

  const active = deriveSidePanel([subagent("b", "working")], [], [], "activity", []);
  expect(active.toggleMode).toBe("active");
  expect(active.toggleLabel).toBe("");
  expect(active.toggleDetail).toBe("1 active");

  const idleFinished = deriveSidePanel([subagent("c", "done")], [], [], "activity", []);
  expect(idleFinished.toggleMode).toBe("idle");
  expect(idleFinished.toggleLabel).toBe("");
  expect(idleFinished.toggleDetail).toBe("1 subagent");
});

test("side panel stays hidden by default, supports multiple PR tabs, and tracks PR states", () => {
  const { store, sent, deliver } = setupStore();
  try {
    expect(store.getState().sidePanelOpen).toBe(false);
    expect(store.getState().openPr).toBeNull();
    expect(store.getState().openPrs).toEqual([]);

    store.actions.openSidePanel();
    expect(store.getState().sidePanelOpen).toBe(false);

    store.actions.openLink("https://example.com/docs");
    expect(store.getState().sidePanelOpen).toBe(false);
    expect(sent.at(-1)).toEqual({ type: "openLink", url: "https://example.com/docs" });

    deliver({ type: "subagents", subagents: [subagent("s1", "working")] });
    expect(store.getState().sidePanelOpen).toBe(false);

    store.actions.toggleSidePanel();
    expect(store.getState().sidePanelOpen).toBe(true);
    expect(store.getState().sidePanelTab).toBe("activity");

    store.actions.toggleSidePanel();
    expect(store.getState().sidePanelOpen).toBe(false);

    const beforePr = sent.length;
    store.actions.openLink("https://github.com/org/repo/pull/99");
    expect(sent.length).toBe(beforePr);
    expect(store.getState().openPr).toEqual({ repository: "org/repo", number: 99 });
    expect(store.getState().openPrs).toEqual([{ repository: "org/repo", number: 99 }]);
    expect(store.getState().sidePanelOpen).toBe(true);
    expect(store.getState().sidePanelTab).toBe("pr");

    store.actions.openLink("https://github.com/org/repo/pull/100");
    expect(store.getState().openPr).toEqual({ repository: "org/repo", number: 100 });
    expect(store.getState().openPrs).toEqual([
      { repository: "org/repo", number: 99 },
      { repository: "org/repo", number: 100 },
    ]);

    store.actions.setPrState({ repository: "org/repo", number: 100 }, "merged");
    expect(store.getState().prStates["org/repo#100"]).toBe("merged");

    store.actions.selectPr("org/repo#99");
    expect(store.getState().openPr).toEqual({ repository: "org/repo", number: 99 });

    store.actions.closePr("org/repo#99");
    expect(store.getState().openPr).toEqual({ repository: "org/repo", number: 100 });
    expect(store.getState().openPrs).toEqual([{ repository: "org/repo", number: 100 }]);

    store.actions.closePr();
    expect(store.getState().openPr).toBeNull();
    expect(store.getState().openPrs).toEqual([]);
    expect(store.getState().prStates).toEqual({});
    expect(store.getState().sidePanelTab).toBe("activity");
    expect(store.getState().sidePanelOpen).toBe(true);

    deliver({ type: "subagents", subagents: [] });
    expect(store.getState().sidePanelOpen).toBe(false);
  } finally {
    vi.useRealTimers();
  }
});
