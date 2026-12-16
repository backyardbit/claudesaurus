import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { expect, test, vi } from "vitest";
import { modelKey } from "../shared/protocol";
import { discoverModels, favorite, readFavorites } from "./modelPicker";

const claude = { id: "claude-acp", name: "Claude" };
const codex = { id: "codex-acp", name: "Codex" };
test("Favorites persist independently for the same model slug on two providers", () => {
  const folder = fs.mkdtempSync(path.join(os.tmpdir(), "model-test-"));
  const file = path.join(folder, "stars.json");
  try {
    const [a, b] = [claude, codex].map((agent) =>
      modelKey({ agent, value: "default", name: "Default", description: null }),
    );
    if (!a || !b) throw new Error("Missing key");
    favorite(a, true, file);
    favorite(b, true, file);
    expect(readFavorites(file)).toEqual([a, b]);
    expect(favorite(a, false, file)).toEqual([b]);
  } finally {
    fs.rmSync(folder, { recursive: true });
  }
});
test("Only usable sessions contribute models, including grouped choices", async () => {
  const publish = vi.fn();
  const picker = discoverModels(async (id) => {
    if (id === claude.id) throw new Error("Sign in");
    return [
      {
        id: "model",
        category: "model",
        type: "select",
        name: "Model",
        currentValue: "a",
        options: [{ group: "g", name: "Group", options: [{ name: "A", value: "a" }] }],
      },
    ];
  }, publish);
  picker.list([claude, codex]);
  await vi.waitFor(() =>
    expect(publish).toHaveBeenLastCalledWith(
      [{ agent: codex, value: "a", name: "A", description: null }],
      false,
    ),
  );
  expect(picker.has(claude.id, "a")).toBe(false);
  expect(picker.has(codex.id, "a")).toBe(true);
});
