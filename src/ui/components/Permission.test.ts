import { expect, test } from "vitest";
import type { PermissionRequest } from "../store";
import { proposalText } from "./Permission";

function request(toolCall: PermissionRequest["toolCall"]): PermissionRequest {
  return { requestId: "r", toolCall, options: [] };
}

test("a mode switch shows the plan it asks approval for", () => {
  const plan = request({
    toolCallId: "t",
    kind: "switch_mode",
    title: "Approve Plan",
    content: [
      { type: "content", content: { type: "text", text: "## Plan\n\n- Add HELLO.md\n" } },
      { type: "diff", path: "/w/a", oldText: null, newText: "x" },
    ],
  });
  expect(proposalText(plan)).toBe("## Plan\n\n- Add HELLO.md");
});

test("other prompts, and a mode switch with nothing to show, have no plan", () => {
  expect(
    proposalText(request({ toolCallId: "t", kind: "switch_mode", title: "Enter plan mode?" })),
  ).toBe("");
  expect(
    proposalText(
      request({
        toolCallId: "t",
        kind: "execute",
        content: [{ type: "content", content: { type: "text", text: "ls" } }],
      }),
    ),
  ).toBe("");
});
