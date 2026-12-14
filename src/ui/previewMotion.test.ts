import { runInNewContext } from "node:vm";
import { expect, test, vi } from "vitest";
import motion from "./previewMotion.js?raw";

function preview() {
  const frames = new Map<number, FrameRequestCallback>();
  let id = 0;
  const parent = {};
  const toggleAttribute = vi.fn();
  const reportError = vi.fn();
  let message: (event: { source: object; data: { claudesaurusMotion: string } }) => void = () => {};
  const window = {
    requestAnimationFrame(callback: FrameRequestCallback) {
      frames.set(++id, callback);
      return id;
    },
    cancelAnimationFrame(handle: number) {
      frames.delete(handle);
    },
    reportError,
  };
  runInNewContext(motion, {
    parent,
    window,
    document: { documentElement: { toggleAttribute } },
    addEventListener(name: string, handler: typeof message) {
      if (name === "message") message = handler;
    },
  });
  return {
    request: window.requestAnimationFrame,
    cancel: window.cancelAnimationFrame,
    mode(claudesaurusMotion: string, source = parent) {
      message({ source, data: { claudesaurusMotion } });
    },
    tick(at: number) {
      const batch = Array.from(frames.values());
      frames.clear();
      for (const callback of batch) callback(at);
    },
    frames,
    toggleAttribute,
    reportError,
  };
}

test("mobile HTML waits through a swipe, resumes once and returns to display rate on desktop", () => {
  const page = preview();
  const times: number[] = [];
  function draw(now: number) {
    times.push(now);
    page.request(draw);
  }
  page.mode("limited");
  page.request(draw);
  page.tick(0);
  page.tick(16);
  page.tick(84);
  page.mode("paused");
  expect(page.frames.size).toBe(0);
  expect(page.toggleAttribute).toHaveBeenLastCalledWith("data-chat-paused", true);
  page.mode("normal", {});
  page.tick(240);
  page.mode("limited");
  page.tick(350);
  page.tick(366);
  page.mode("normal");
  page.tick(382);
  page.tick(398);
  expect(times).toEqual([0, 84, 350, 382, 398]);
  expect(page.toggleAttribute).toHaveBeenLastCalledWith("data-chat-paused", false);
});

test("preview callbacks can cancel each other and a thrown error does not strand the next draw", () => {
  const page = preview();
  const draw = vi.fn();
  page.request(() => {
    page.cancel(cancelled);
    throw new Error("draw failed");
  });
  const cancelled = page.request(draw);
  page.request(draw);
  page.tick(10);
  expect(draw).toHaveBeenCalledTimes(1);
  expect(page.reportError).toHaveBeenCalledTimes(1);
  expect(page.frames.size).toBe(0);
  page.mode("paused");
  page.cancel(page.request(draw));
  page.mode("limited");
  expect(page.frames.size).toBe(0);
});
