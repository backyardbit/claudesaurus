import { afterEach, expect, test, vi } from "vitest";
import { preparePane, watchChildren } from "./children";

afterEach(() => {
  watchChildren(null);
  vi.unstubAllEnvs();
});

test("A local subagent receives the parent's Node executable and its own pane token", () => {
  vi.stubEnv(
    "NATIVE_BOOT",
    JSON.stringify(["python3", "-I", "-c", "bootstrap", "--child", "digest", "42"]),
  );
  vi.stubEnv("NODE_PATH", "/host/node_modules");
  const args = ["--agent", "codex", "--result-file", "/project/result", "--effort", "high"];
  const pane = preparePane(args, null);
  expect(pane.command.slice(7, 9)).toEqual([process.execPath, "/host/node_modules"]);
  const token = pane.command[9];
  expect(token).toMatch(/^[0-9a-f]{24}$/);
  expect(pane.command.slice(10)).toEqual(args);
  pane.started("block:123");
  const observe = vi.fn();
  watchChildren(observe);
  watchChildren(observe);
  expect(observe).toHaveBeenCalledExactlyOnceWith({ token, block: "block:123", host: null });
});

test("Cross-host children use remote tools and preserve the Rex destination", () => {
  vi.stubEnv("NATIVE_BOOT", JSON.stringify(["bootstrap"]));
  vi.stubEnv("NODE_PATH", "/private/local");
  const observe = vi.fn();
  watchChildren(observe);
  const pane = preparePane(["--parent-socket", "parent", "--chat-socket", "chat"], "odyssey");
  expect(pane.command.slice(1, 3)).toEqual(["node", ""]);
  expect(pane.command).not.toContain("/private/local");
  pane.started("block:456");
  expect(observe).toHaveBeenCalledExactlyOnceWith({
    token: pane.command[3],
    block: "block:456",
    host: "odyssey",
  });
});
