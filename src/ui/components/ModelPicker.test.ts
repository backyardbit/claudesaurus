import { expect, test } from "vitest";
import type { ModelChoice } from "../../shared/protocol";
import { filterModels } from "./ModelPicker";

function model(name: string, description: string | null = null): ModelChoice {
  return {
    name,
    value: name.toLowerCase(),
    description,
    agent: { id: "sample", name: "Provider" },
  };
}

const choices = [
  model("One", "High speed"),
  model("High speed mini"),
  model("High speed pro"),
  model("High speed"),
  model("Other"),
  model("Speed high"),
];

test("model search preserves order within exact, favorite, label and description matches", () => {
  const hits = filterModels(choices, " HIGH speed ", (m) => m.name === "High speed pro");
  expect(hits.map((m) => m.name)).toEqual([
    "High speed",
    "High speed pro",
    "High speed mini",
    "Speed high",
    "One",
  ]);
});

test("empty search keeps favorites first and allows matching provider names", () => {
  for (const query of ["", "provider"]) {
    const hits = filterModels(choices, query, (m) => m.name === "Other");
    expect(hits.map((m) => m.name)).toEqual([
      "Other",
      "One",
      "High speed mini",
      "High speed pro",
      "High speed",
      "Speed high",
    ]);
  }
});
