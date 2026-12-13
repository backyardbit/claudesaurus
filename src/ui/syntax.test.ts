import { expect, test } from "vitest";
import { tokens } from "./syntax";

test("syntax ranges use DOM offsets across Unicode and language aliases", () => {
  const source = 'const animal = "🦕";\nconst count = 42;';
  const spans = tokens("js", source).map(([start, end, color]) => [
    source.slice(start, end),
    color,
  ]);
  expect(spans).toContainEqual(['"🦕"', "string"]);
  expect(spans).toContainEqual(["42", "number"]);
  expect(spans.filter(([, color]) => color === "keyword")).toHaveLength(2);
  expect(tokens("unknown-lang", source)).toEqual([]);
});
