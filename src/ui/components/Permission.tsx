import type { ToolCallContent } from "@agentclientprotocol/sdk";
import { ShieldQuestion } from "lucide-react";
import { useState } from "react";
import { type PermissionRequest, useActions, useAppState } from "../store";
import { Markdown } from "./Markdown";

const REJECT_KINDS = new Set(["reject_once", "reject_always"]);

export function proposalText(request: PermissionRequest) {
  if (request.toolCall.kind !== "switch_mode") return "";
  return (request.toolCall.content ?? [])
    .flatMap((entry: ToolCallContent) =>
      entry.type === "content" && entry.content.type === "text" ? [entry.content.text] : [],
    )
    .join("\n\n")
    .trim();
}

export function Permission({ request }: { request: PermissionRequest }) {
  const actions = useActions();
  const agentName = useAppState((state) => state.agent?.name ?? "The agent");
  const [feedback, setFeedback] = useState("");
  const proposal = proposalText(request);
  const reject = request.options.find((option) => REJECT_KINDS.has(option.kind));
  return (
    <div className="permission">
      <div className="permission-title">
        <ShieldQuestion size={15} />
        <span>{request.toolCall.title ?? `${agentName} wants to use a tool`}</span>
      </div>
      {proposal && (
        <div className="permission-plan">
          <Markdown text={proposal} streaming={false} />
        </div>
      )}
      {proposal && reject && (
        <input
          className="question-input permission-feedback"
          value={feedback}
          placeholder={`Or tell ${agentName} what to change, and press Enter`}
          onChange={(event) => setFeedback(event.target.value)}
          onKeyDown={(event) => {
            if (event.key !== "Enter" || event.nativeEvent.isComposing) return;
            if (feedback.trim() === "") return;
            actions.answerPermission(request.requestId, reject.optionId, feedback);
          }}
        />
      )}
      <div className="permission-options">
        {request.options.map((option, index) => (
          <button
            type="button"
            key={option.optionId}
            className={REJECT_KINDS.has(option.kind) ? "button" : "button primary"}
            onClick={() =>
              actions.answerPermission(
                request.requestId,
                option.optionId,
                option === reject ? feedback : "",
              )
            }
          >
            <kbd>{index + 1}</kbd> {option.name}
          </button>
        ))}
      </div>
    </div>
  );
}
