import type { ToolCallContent } from "@agentclientprotocol/sdk";
import { ShieldQuestion } from "lucide-react";
import { useState } from "react";
import { type PermissionRequest, useActions, useAppState } from "../store";
import { Markdown } from "./Markdown";

const REJECT_KINDS = new Set(["reject_once", "reject_always"]);

export function proposalText(request: PermissionRequest) {
  if (request.toolCall.kind !== "switch_mode") return "";
  return (request.toolCall.content ?? [])
    .flatMap((e: ToolCallContent) =>
      e.type === "content" && e.content.type === "text" ? [e.content.text] : [],
    )
    .join("\n\n")
    .trim();
}

export function Permission({ request }: { request: PermissionRequest }) {
  const actions = useActions();
  const agentName = useAppState((s) => s.agent?.name ?? "The agent");
  const [feedback, setFeedback] = useState("");
  const proposal = proposalText(request);
  const reject = request.options.find((o) => REJECT_KINDS.has(o.kind));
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
          onChange={(e) => setFeedback(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.nativeEvent.isComposing && feedback.trim()) {
              actions.answerPermission(request.requestId, reject.optionId, feedback);
            }
          }}
        />
      )}
      <div className="permission-options">
        {request.options.map((o, i) => (
          <button
            type="button"
            key={o.optionId}
            className={REJECT_KINDS.has(o.kind) ? "button" : "button primary"}
            onClick={() =>
              actions.answerPermission(request.requestId, o.optionId, o === reject ? feedback : "")
            }
          >
            <kbd>{i + 1}</kbd> {o.name}
          </button>
        ))}
      </div>
    </div>
  );
}
