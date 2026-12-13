import { expect, test } from "vitest";
import type { PhoneInput } from "../shared/phone";
import { phoneKeys } from "./mobile";
import { pixelSize } from "./offscreenPrototype";

test("each Kitty row matches Rex pixels, including odd heights and splits", () => {
  expect(pixelSize(103, 33, 24, 53)).toEqual({ width: 2472, height: 1749 });
  expect(pixelSize(51, 33, 24, 53)).toEqual({ width: 1224, height: 1749 });
  expect(pixelSize(55, 31, 21, 43)).toEqual({ width: 1155, height: 1333 });
});

test("large panes retain their aspect ratio and whole image rows", () => {
  const { width, height } = pixelSize(240, 85, 24, 53);
  expect(width).toBeLessThanOrEqual(4800);
  expect(height).toBeLessThanOrEqual(3200);
  expect(height % 85).toBe(0);
  expect(width / height).toBeCloseTo((240 * 24) / (85 * 53), 3);
});

test("desktop wheel steps cover a whole number of Retina points even with odd cell heights", () => {
  const events: PhoneInput[] = [];
  const input = phoneKeys((event) => events.push(event), 103, 33, true);
  input(Buffer.from("\x1b[<64;52;17M\x1b[<65;52;17M"));
  expect(events).toEqual([
    { x: 0.5, y: 0.5, scroll: -2 },
    { x: 0.5, y: 0.5, scroll: 2 },
  ]);
});
