import { z } from "zod";
import type {
  ProjectCardBlock,
  ProjectCardButton,
  ProjectMessage,
  ProjectNotice,
  ProjectStep,
} from "../../shared/projects";

export const text = z
  .string()
  .nullish()
  .transform((value) => value || null)
  .catch(null);
export const count = z.coerce
  .number()
  .nullish()
  .transform((value) => value ?? null)
  .catch(null);
export const flag = z.boolean().catch(false);

export function listOf<T>(item: z.ZodType<T>) {
  return z
    .array(item.nullable().catch(null))
    .catch([])
    .transform((items) => items.flatMap((entry) => (entry === null ? [] : [entry])));
}

const ThreadStatusSchema = z.enum([
  "needs_input",
  "failed",
  "working",
  "idle",
  "resolved",
  "archived",
]);

const SessionSchema = z
  .object({
    id: z.string(),
    title: text,
    status_bucket: text,
    current_step: text,
    steps_completed: count,
    steps_total: count,
  })
  .transform((session) => ({
    id: session.id,
    title: session.title,
    bucket: session.status_bucket,
    currentStep: session.current_step,
    stepsCompleted: session.steps_completed,
    stepsTotal: session.steps_total,
  }));

const FileSchema = z
  .object({ id: z.string(), filename: z.string(), path: text, size_bytes: count })
  .transform((file) => ({
    id: file.id,
    filename: file.filename,
    path: file.path,
    sizeBytes: file.size_bytes,
  }));

const AttachmentSchema = z
  .object({ file_id: text, id: text, filename: z.string(), mime_type: text })
  .transform((attachment, context) => {
    const id = attachment.file_id ?? attachment.id;
    if (id === null) {
      context.addIssue({ code: "custom", message: "An attachment needs an id." });
      return z.NEVER;
    }
    return { id, filename: attachment.filename, mimeType: attachment.mime_type };
  });

const ReactionSchema = z
  .object({ glyph: text, emoji: text, count: count, viewer_reacted: flag })
  .transform((reaction, context) => {
    const emoji = reaction.glyph ?? reaction.emoji;
    if (emoji === null) {
      context.addIssue({ code: "custom", message: "A reaction needs an emoji." });
      return z.NEVER;
    }
    return { emoji, count: reaction.count ?? 0, mine: reaction.viewer_reacted };
  });

const rich = z
  .union([
    z.string(),
    z
      .object({ type: z.literal("link"), text: z.string(), url: z.string() })
      .transform((link) => `[${link.text}](${link.url})`),
    z.object({ type: z.literal("time"), at: z.string() }).transform((time) => time.at),
  ])
  .nullish()
  .transform((value) => value || null)
  .catch(null);
const richLine = rich.transform((value) => value ?? "");

const ButtonSchema = z
  .object({
    type: z.literal("button"),
    id: z.string().min(1),
    label: richLine,
    style: z.enum(["primary", "danger", "default"]).catch("default"),
  })
  .transform(
    (button): ProjectCardButton => ({
      id: button.id,
      label: button.label || button.id,
      style: button.style,
    }),
  );

const BadgeSchema = z.object({ type: z.literal("badge"), text: richLine });

const CellSchema = z
  .object({ label: rich, value: richLine, tone: text })
  .transform((cell) => ({ label: cell.label, value: cell.value, tone: cell.tone }));

const BlockSchema = z.object({
  type: z.string(),
  text: richLine,
  label: rich,
  accessory: z.union([ButtonSchema, BadgeSchema]).nullable().catch(null),
  fields: listOf(CellSchema),
  columns: listOf(CellSchema),
  headers: listOf(richLine),
  rows: listOf(listOf(richLine)),
  value: count,
  max: count,
  elements: listOf(ButtonSchema),
});

function cardBlocks(block: z.infer<typeof BlockSchema>): ProjectCardBlock[] {
  const after: ProjectCardBlock[] = [];
  if (block.accessory !== null && "id" in block.accessory) {
    after.push({ type: "actions", buttons: [block.accessory] });
  } else if (block.accessory?.text) {
    after.push({ type: "context", text: block.accessory.text });
  }
  switch (block.type) {
    case "header":
      return block.text ? [{ type: "header", text: block.text }, ...after] : after;
    case "section":
      return block.text || block.label
        ? [{ type: "section", text: block.text, label: block.label }, ...after]
        : after;
    case "context":
      return block.text ? [{ type: "context", text: block.text }] : [];
    case "fields":
    case "columns": {
      const fields = block.type === "fields" ? block.fields : block.columns;
      return fields.length > 0 ? [{ type: "fields", fields }] : [];
    }
    case "table":
      return block.headers.length > 0 || block.rows.length > 0
        ? [{ type: "table", headers: block.headers, rows: block.rows }]
        : [];
    case "progress":
      return block.value !== null && block.max !== null
        ? [{ type: "progress", value: block.value, max: block.max, label: block.label }]
        : [];
    case "divider":
      return [{ type: "divider" }];
    case "actions":
      return block.elements.length > 0 ? [{ type: "actions", buttons: block.elements }] : [];
    default:
      return [];
  }
}

const DecisionSchema = z
  .object({
    question: z.string().min(1),
    options: z
      .array(z.object({ label: z.string(), consequence: text }))
      .min(1)
      .transform((options) =>
        options.map((option) => ({ label: option.label, consequence: option.consequence })),
      ),
    recommended: z.number().int().nullable().catch(null),
    reason: text,
  })
  .transform((decision) => ({
    question: decision.question,
    options: decision.options,
    recommended: decision.recommended,
    reason: decision.reason,
  }));

const NoticeSchema = z.object({
  kind: z.string(),
  text: richLine,
  tool: text,
  content: text,
  thread_root_id: text,
  link_thread_id: text,
  message_ids: listOf(z.string()),
  retracted: flag,
  family: text,
  input: z
    .object({ blocks: listOf(BlockSchema) })
    .nullable()
    .catch(null),
  decision: DecisionSchema.nullable().catch(null),
});

const DecisionStateSchema = z
  .object({ type: text, reason: text, option_index: count })
  .nullable()
  .catch(null);
const CardStateSchema = z
  .object({ open: z.boolean().nullable().catch(null), answers_decision_thread_root_id: text })
  .nullable()
  .catch(null);

type NoticeState = {
  decision: z.infer<typeof DecisionStateSchema>;
  card: z.infer<typeof CardStateSchema>;
};

const HIDDEN_TOOLS = new Set(["decide", "resolve_project_proposal", "resolve_project_setup"]);
const HIDDEN_KINDS = new Set([
  "attached_outputs_updated",
  "recap",
  "thread_progress",
  "browser_window",
  "queued",
]);
const STEP_MARKS = new Map<string, ProjectStep["state"]>([
  ["✓", "done"],
  ["✔", "done"],
  ["✅", "done"],
  ["✱", "active"],
  ["○", "pending"],
  ["◯", "pending"],
  ["•", "pending"],
]);

function statusOf(body: string): ProjectNotice {
  const [title = "", ...rest] = body.split("\n");
  const steps = rest.flatMap((line): ProjectStep[] => {
    const trimmed = line.trim();
    if (trimmed === "") return [];
    const [mark = ""] = trimmed;
    const state = STEP_MARKS.get(mark);
    if (state === undefined) return [{ state: "pending", text: trimmed }];
    return [{ state, text: trimmed.slice(mark.length).replace(/^️/, "").trim() }];
  });
  return { kind: "status", title: title.trim(), steps };
}

function outcomeOf(state: NoticeState["decision"], options: { label: string }[]): string | null {
  if (state === null || state.type === "open") return null;
  if (state.type === "closed") return state.reason ?? "closed";
  if (state.type === "chosen") {
    const chosen = state.option_index === null ? undefined : options[state.option_index];
    return chosen?.label ?? "answered";
  }
  return "closed";
}

export function noticeOf(body: string, state: NoticeState): ProjectNotice {
  let decoded: z.infer<typeof NoticeSchema> | null = null;
  try {
    decoded = NoticeSchema.parse(JSON.parse(body));
  } catch {}
  if (decoded === null) return { kind: "text", text: body };
  const plain: ProjectNotice = decoded.text
    ? { kind: "text", text: decoded.text }
    : { kind: "hidden" };
  switch (decoded.kind) {
    case "status":
      return statusOf(decoded.text);
    case "activity":
      if (decoded.tool !== null && HIDDEN_TOOLS.has(decoded.tool)) return { kind: "hidden" };
      if (decoded.tool === "ask_decision") {
        if (decoded.decision === null) return plain;
        return {
          kind: "decision",
          decision: decoded.decision,
          outcome: outcomeOf(state.decision, decoded.decision.options),
        };
      }
      return {
        kind: "activity",
        tool: decoded.tool,
        text: decoded.text,
        detail: decoded.content,
        threadId: decoded.link_thread_id ?? decoded.thread_root_id,
      };
    case "message_routed":
      return { kind: "routed", threadId: decoded.thread_root_id, messageIds: decoded.message_ids };
    case "thread_started":
      return decoded.retracted
        ? { kind: "hidden" }
        : { kind: "thread-started", threadId: decoded.thread_root_id };
    case "widget": {
      const blocks = decoded.family === "blocks" ? (decoded.input?.blocks ?? []) : [];
      const usable = blocks.flatMap(cardBlocks);
      if (usable.length === 0) return plain;
      return {
        kind: "card",
        text: decoded.text,
        blocks: usable,
        open: state.card?.open !== false,
        decisionThreadId: state.card?.answers_decision_thread_root_id ?? null,
      };
    }
    case "error":
      return { kind: "error", text: decoded.text };
    default:
      return HIDDEN_KINDS.has(decoded.kind) ? { kind: "hidden" } : plain;
  }
}

export const MessageSchema = z
  .object({
    id: z.string(),
    thread_root_id: text,
    client_message_id: text,
    author_account_id: text,
    author_session_id: text,
    body: z.string().catch(""),
    server_notice: flag,
    created_at: z.string(),
    edited_at: text,
    in_timeline: z.boolean().nullable().catch(null),
    in_reply_to_message_id: text,
    has_thread: flag,
    display_name: text,
    thread_preview: text,
    reply_count: count,
    last_reply_at: text,
    thread_status: ThreadStatusSchema.nullable().catch(null),
    resolved_at: text,
    remind_at: text,
    start_failure_code: text,
    has_unread: flag,
    bound_sessions: listOf(SessionSchema),
    attached_outputs: listOf(FileSchema),
    attachments: listOf(AttachmentSchema),
    reactions: listOf(ReactionSchema),
    decision_state: DecisionStateSchema,
    card_state: CardStateSchema,
  })
  .transform(
    (message): ProjectMessage => ({
      id: message.id,
      threadId: message.thread_root_id ?? message.id,
      clientMessageId: message.client_message_id,
      authorAccountId: message.author_account_id,
      sessionId: message.author_session_id,
      body: message.server_notice ? "" : message.body,
      notice: message.server_notice
        ? noticeOf(message.body, { decision: message.decision_state, card: message.card_state })
        : null,
      createdAt: message.created_at,
      editedAt: message.edited_at,
      inTimeline: message.in_timeline === true,
      inReplyToId: message.in_reply_to_message_id,
      isThread: message.has_thread,
      displayName: message.display_name,
      preview: message.thread_preview,
      replyCount: message.reply_count ?? 0,
      lastReplyAt: message.last_reply_at,
      threadStatus: message.has_thread ? message.thread_status : null,
      resolvedAt: message.resolved_at,
      remindAt: message.remind_at,
      startFailed: message.start_failure_code !== null,
      hasUnread: message.has_unread,
      sessions: message.bound_sessions,
      files: message.attached_outputs,
      attachments: message.attachments,
      reactions: message.reactions,
    }),
  );
