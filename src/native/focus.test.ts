import { expect, test, vi } from "vitest";
import { focusReport, splitFocus } from "./focus";

test("a focus-out cancels an in-flight Rex focus check", async () => {
  const activate = vi.fn();
  const focus = splitFocus("block:left", async () => true);
  await Promise.all([focus(true, activate), focus(false, activate)]);
  expect(activate).not.toHaveBeenCalled();
});

test("only the latest focus request can activate a split", async () => {
  const first = vi.fn();
  const last = vi.fn();
  const focus = splitFocus("block:right", async () => true);
  await Promise.all([focus(true, first), focus(false, first), focus(true, last)]);
  expect(first).not.toHaveBeenCalled();
  expect(last).toHaveBeenCalledTimes(1);
});

test("missing, unselected and unreachable Rex panes cannot request focus", async () => {
  const activate = vi.fn();
  await splitFocus(null, async () => true)(true, activate);
  await splitFocus("block:left", async () => false)(true, activate);
  await splitFocus("block:left", async () => {
    throw new Error("session closed");
  })(true, activate);
  expect(activate).not.toHaveBeenCalled();
});

test("coalesced focus reports use the last state and ignore pasted sequences", () => {
  expect(focusReport("\x1b[O\x1b[I")).toBe(true);
  expect(focusReport("\x1b[I\x1b[O")).toBe(false);
  expect(focusReport("\x1b[200~\x1b[I\x1b[201~")).toBeUndefined();
  expect(focusReport("\t")).toBeUndefined();
});
