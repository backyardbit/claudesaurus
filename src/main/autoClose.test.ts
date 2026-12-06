import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { createAutoClose } from "./autoClose";

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

function pane(busy = () => false) {
  const close = vi.fn();
  return { close, auto: createAutoClose({ busy, close }) };
}

test("a subagent's pane closes after its turn ends, unless another turn starts first", () => {
  const { close, auto } = pane();
  auto.turnStarted();
  auto.turnEnded("end_turn");
  vi.advanceTimersByTime(1000);
  auto.turnStarted();
  vi.runAllTimers();
  expect(close).not.toHaveBeenCalled();
  auto.turnEnded("end_turn");
  vi.runAllTimers();
  expect(close).toHaveBeenCalledTimes(1);
});

test("a pane the user is using stays open for a minute after their last input, or until they leave", () => {
  const { close, auto } = pane();
  auto.turnEnded("end_turn");
  auto.looked();
  vi.advanceTimersByTime(50_000);
  auto.looked();
  vi.advanceTimersByTime(50_000);
  expect(close).not.toHaveBeenCalled();
  auto.focus(false);
  vi.advanceTimersByTime(4000);
  expect(close).toHaveBeenCalledTimes(1);
});

test("focus alone does not count as looking, since Rex focuses a pane in a session no one views", () => {
  const { close, auto } = pane();
  auto.focus(true);
  auto.turnEnded("end_turn");
  vi.advanceTimersByTime(4000);
  expect(close).toHaveBeenCalledTimes(1);
});

test("a pane reopened to read stays a minute, then closes", () => {
  const { close, auto } = pane();
  auto.historyLoaded();
  vi.advanceTimersByTime(30_000);
  expect(close).not.toHaveBeenCalled();
  vi.advanceTimersByTime(30_000);
  expect(close).toHaveBeenCalledTimes(1);
});

test("a pane stays open after a failed turn, or once the user has written in it", () => {
  const failed = pane();
  failed.auto.turnEnded("error");
  const joined = pane();
  joined.auto.userWrote();
  joined.auto.turnEnded("end_turn");
  vi.runAllTimers();
  expect(failed.close).not.toHaveBeenCalled();
  expect(joined.close).not.toHaveBeenCalled();
});

test("a pane stays open while its agent waits for an answer or its own background work", () => {
  let busy = true;
  const { close, auto } = pane(() => busy);
  auto.asked();
  auto.turnEnded("end_turn");
  vi.runAllTimers();
  auto.answered();
  auto.consider();
  vi.runAllTimers();
  expect(close).not.toHaveBeenCalled();
  busy = false;
  auto.consider();
  vi.runAllTimers();
  expect(close).toHaveBeenCalledTimes(1);
});
