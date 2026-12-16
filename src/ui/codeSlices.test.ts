import { expect, test } from "vitest";
import { codeSlices, sliceTokens } from "./codeSlices";
import { tokens } from "./syntax";

test("multiline colors cross slices without splitting text or changing UTF-16 offsets", () => {
  const source = `/*${"🦕\n".repeat(80)}*/ const value = 42;`;
  const slices = codeSlices(source);
  expect(slices.map((part) => part.text).join("")).toBe(source);
  expect(slices).toHaveLength(3);
  const colors = sliceTokens(slices, tokens("js", source));
  expect(colors[0]).toEqual([[0, 122, "comment"]]);
  expect(colors[1]).toEqual([[0, 120, "comment"]]);
  expect(colors[2]?.slice(0, 2)).toEqual([
    [0, 2, "comment"],
    [3, 8, "keyword"],
  ]);
  expect(codeSlices("x\n".repeat(40))).toHaveLength(1);
});
