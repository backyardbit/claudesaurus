import { expect, test } from "vitest";
import { effortAppearance } from "./EffortChip";

const VALUES = ["default", "low", "medium", "high", "xhigh", "max"];

test("reserves neutral bars for default and follows the terminal spectrum", () => {
  const stops = VALUES.map((_, i) => effortAppearance(VALUES, i));
  expect(stops.map((s) => s.bars)).toEqual([0, 1, 2, 3, 4, 5]);
  expect(stops.map((s) => s.color)).toEqual([
    "var(--faint)",
    "var(--green)",
    "var(--blue)",
    "color-mix(in srgb, var(--blue), var(--magenta, #9860fa) 50%)",
    "var(--magenta, #9860fa)",
    "var(--red)",
  ]);
});

test("interpolates the color while the bars follow the nearest level", () => {
  expect(effortAppearance(VALUES, 1.25)).toEqual({
    color: "color-mix(in srgb, var(--green), var(--blue) 25%)",
    bars: 1,
  });
  expect(effortAppearance(VALUES, 1.75).bars).toBe(2);
});

test("shorter lists still use the full spectrum", () => {
  expect(effortAppearance(["low", "high"], 0).bars).toBe(1);
  expect(effortAppearance(["low", "high"], 1)).toEqual({ color: "var(--red)", bars: 5 });
  expect(effortAppearance(["high"], 0).bars).toBe(5);
});
