import { expect, test } from "vitest";
import { markGroups, prompts } from "./Minimap";

test("keeps real prompts, attachments and the last reply before an internal update", () => {
  const user = {
    kind: "user" as const,
    id: "a",
    messageId: null,
    images: [],
    text: "original prompt",
  };
  const answer = { kind: "assistant" as const, id: "b", messageId: null, text: "working" };
  expect(
    prompts([
      user,
      answer,
      { ...answer, id: "c", text: "finished" },
      { ...user, id: "d", text: "<background-update>done" },
      { ...answer, id: "e", text: "automated" },
      { ...user, id: "f", text: "<parent-message>hi" },
      { ...user, id: "g", text: "<subagent-update>ok" },
      { ...user, id: "h", text: "", images: [{ data: "abc", mimeType: "image/png" }] },
      { ...user, id: "i", text: "[a.txt](file:///a.txt)" },
    ]),
  ).toEqual([
    { id: "a", index: 0, text: "original prompt", reply: "finished" },
    { id: "h", index: 1, text: "[1 image]", reply: "" },
    { id: "i", index: 2, text: "[1 file] [a.txt](file:///a.txt)", reply: "" },
  ]);
});
test("compressed marks cover each prompt exactly once even in small panes", () => {
  for (const count of [3, 12, 107, 1000]) {
    for (const height of [1, 70, 600]) {
      const groups = markGroups(count, height);
      expect(groups.length).toBe(Math.min(count, Math.max(1, Math.floor(height / 6))));
      expect(
        groups.flatMap(({ start, end }) =>
          Array.from({ length: end - start }, (_, i) => start + i),
        ),
      ).toEqual(Array.from({ length: count }, (_, i) => i));
    }
  }
});
