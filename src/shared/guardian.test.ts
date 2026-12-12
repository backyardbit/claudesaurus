import { expect, test } from "vitest";
import { guardianReview } from "./guardian";

function review(text: string, toolCallId = "guardian_assessment:1") {
  return guardianReview({
    toolCallId,
    content: [{ type: "content", content: { type: "text", text } }],
  });
}

test("Codex reviews show the action while running and the verdict when settled", () => {
  expect(review("Status: In progress\nAction: exec pnpm check")).toEqual({
    label: "Reviewing",
    detail: "exec pnpm check",
  });
  expect(review("Status: Approved\nAction: exec pnpm check\nRisk: low")).toEqual({
    label: "Approved",
    detail: "exec pnpm check",
  });
  expect(review("Status: Denied\nAction: MCP search on docs\nRationale: unavailable")).toEqual({
    label: "Denied",
    detail: "MCP search on docs",
  });
});

test("ordinary tool output and reviews without an action keep their original summaries", () => {
  expect(review("Status: Approved\nAction: exec ls", "shell:1")).toBeNull();
  expect(review("Status: Denied\nRationale: no\nAction: exec ls")).toBeNull();
});
