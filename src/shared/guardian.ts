import type { ToolCallUpdate } from "@agentclientprotocol/sdk";

export function guardianReview({
  toolCallId,
  content,
}: Pick<ToolCallUpdate, "toolCallId" | "content">) {
  if (!toolCallId.startsWith("guardian_assessment:")) return null;
  for (const block of content ?? []) {
    if (block.type !== "content" || block.content.type !== "text") continue;
    const match = /^Status: (In progress|Approved|Denied|Aborted|Timed out)\r?\nAction: (.+)/.exec(
      block.content.text,
    );
    if (match?.[1] && match[2]?.trim()) {
      return {
        label: match[1] === "In progress" ? "Reviewing" : match[1],
        detail: match[2].trim(),
      };
    }
  }
  return null;
}
