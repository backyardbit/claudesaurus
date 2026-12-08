import {
  CheckCircle2Icon,
  CheckIcon,
  CircleIcon,
  HammerIcon,
  MessageSquareIcon,
  Trash2Icon,
  XCircleIcon,
} from "lucide-react";
import { type ReactNode, useRef, useState } from "react";
import type {
  PullRequestRef,
  PullRequestReviewCommentDraft,
  PullRequestReviewThread,
  PullRequestReviewVerdict,
  PullRequestThreadComment,
} from "~/contracts";
import { callPr } from "~/lib/prApi";
import { Button, cn, EditButton, isCommentSubmitShortcut, Textarea, toastManager } from "../ui";
import { PullRequestMarkdown, PullRequestMarkdownEditor } from "./PullRequestMarkdown";
import { PullRequestReactionBar } from "./PullRequestReactions";
import { formatRelativeTimeLabel, PullRequestActorLabel } from "./pullRequestPresentation";

export type PendingReviewComment = PullRequestReviewCommentDraft & { readonly id: string };

let pendingCommentSeq = 0;
export const nextPendingReviewCommentId = () => `pending-review-comment-${++pendingCommentSeq}`;

const CARD = "mx-3 my-2 rounded-xl border border-border/70 bg-background p-3 text-sm shadow-sm";

const VERDICTS: ReadonlyArray<{
  value: PullRequestReviewVerdict;
  label: string;
  sent: string;
  icon: ReactNode;
}> = [
  {
    value: "comment",
    label: "Comment",
    sent: "Review submitted",
    icon: <MessageSquareIcon className="size-3" />,
  },
  {
    value: "approve",
    label: "Approve",
    sent: "Pull request approved",
    icon: <CheckIcon className="size-3" />,
  },
  {
    value: "request-changes",
    label: "Request changes",
    sent: "Changes requested",
    icon: <XCircleIcon className="size-3" />,
  },
];

export function DiffCommentAnnotation({
  rangeLabel,
  onCancel,
  onComment,
  submitLabel = "Comment",
  secondaryAction,
}: {
  rangeLabel: string;
  onCancel: () => void;
  onComment: (text: string) => void;
  submitLabel?: string;
  secondaryAction?: {
    label: string;
    icon?: ReactNode;
    allowEmpty?: boolean;
    onAction: (text: string) => void;
  };
}) {
  const [text, setText] = useState("");
  const trimmed = text.trim();
  return (
    <div
      data-diff-comment-annotation
      className="px-3 py-2 font-sans text-foreground"
      contentEditable={false}
      onPointerDown={(e) => e.stopPropagation()}
    >
      <Textarea
        autoFocus
        unstyled
        size="sm"
        value={text}
        placeholder="Add a comment…"
        aria-label={`Comment on lines ${rangeLabel}`}
        className="relative inline-flex w-full rounded-md border border-border/50 bg-background/20 font-sans text-foreground transition-colors focus-within:border-border/70 [&_[data-slot=textarea]]:min-h-12 [&_[data-slot=textarea]]:cursor-text [&_[data-slot=textarea]]:px-2.5 [&_[data-slot=textarea]]:py-1.5 [&_[data-slot=textarea]]:font-sans [&_[data-slot=textarea]]:text-xs [&_[data-slot=textarea]]:leading-5"
        onChange={(e) => setText(e.target.value)}
        onFocus={(e) => {
          const end = e.currentTarget.value.length;
          e.currentTarget.setSelectionRange(end, end);
        }}
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            e.preventDefault();
            onCancel();
          } else if (isCommentSubmitShortcut(e, trimmed, false)) {
            e.preventDefault();
            onComment(trimmed);
          }
        }}
      />
      <div className="mt-1.5 flex items-center gap-1">
        <span className="mr-auto text-[10px] text-muted-foreground/70">⌘/Ctrl Enter to send</span>
        <Button
          className="text-muted-foreground hover:text-foreground"
          variant="ghost"
          size="xs"
          onClick={onCancel}
        >
          Cancel
        </Button>
        {secondaryAction ? (
          <Button
            size="xs"
            variant="outline"
            disabled={!secondaryAction.allowEmpty && !trimmed}
            onClick={() => secondaryAction.onAction(trimmed)}
          >
            {secondaryAction.icon}
            {secondaryAction.label}
          </Button>
        ) : null}
        <Button size="xs" disabled={!trimmed} onClick={() => onComment(trimmed)}>
          {submitLabel}
        </Button>
      </div>
    </div>
  );
}

export function PullRequestReviewBar({
  reference,
  verdicts,
  comments,
  summary,
  onSummaryChange,
  onClearComments,
  onSubmitted,
}: {
  reference: PullRequestRef;
  verdicts: ReadonlyArray<PullRequestReviewVerdict>;
  comments: ReadonlyArray<PendingReviewComment>;
  summary: string;
  onSummaryChange: (next: string) => void;
  onClearComments: () => void;
  onSubmitted: (submittedIds: ReadonlyArray<string>, submittedBody: string) => void;
}) {
  const [pending, setPending] = useState(false);
  const offered = VERDICTS.filter((v) => verdicts.includes(v.value));
  if (offered.length === 0) return null;

  const submit = async (verdict: (typeof VERDICTS)[number]) => {
    if (pending) return;
    setPending(true);
    const res = await callPr("submitReview", {
      ...reference,
      verdict: verdict.value,
      body: summary,
      comments: comments.map(({ id: _id, ...draft }) => draft),
    });
    setPending(false);
    if (res._tag === "Failure") {
      toastManager.add({ type: "error", title: "The review could not be submitted" });
      return;
    }
    toastManager.add({ type: "success", title: verdict.sent });
    onSubmitted(
      comments.map((c) => c.id),
      summary,
    );
  };

  return (
    <div className="px-4 py-3">
      <div className="flex items-center gap-2 text-xs text-muted-foreground">
        <span>
          {comments.length === 0
            ? "No line comments yet"
            : `${comments.length} ${comments.length === 1 ? "comment" : "comments"} pending`}
        </span>
        {comments.length > 0 ? (
          <Button size="xs" variant="ghost" disabled={pending} onClick={onClearComments}>
            Discard
          </Button>
        ) : null}
      </div>
      <Textarea
        size="sm"
        className="mt-2"
        value={summary}
        placeholder="Summarize your review (optional)"
        aria-label="Review summary"
        onChange={(e) => onSummaryChange(e.target.value)}
      />
      <div className="mt-2 flex flex-wrap justify-end gap-2">
        {offered.map((v) => (
          <Button
            key={v.value}
            size="xs"
            variant={v.value === "comment" ? "outline" : "default"}
            disabled={
              pending || (v.value !== "approve" && !summary.trim() && comments.length === 0)
            }
            onClick={() => void submit(v)}
          >
            <span className="flex items-center gap-1.5">
              {v.icon}
              {v.label}
            </span>
          </Button>
        ))}
      </div>
    </div>
  );
}

export const PendingReviewCommentCard = ({
  comment,
  onRemove,
}: {
  comment: PendingReviewComment;
  onRemove: () => void;
}) => (
  <div
    className={cn(CARD, "border-dashed")}
    contentEditable={false}
    onPointerDown={(e) => e.stopPropagation()}
  >
    <div className="flex items-center gap-2 text-xs text-muted-foreground">
      <MessageSquareIcon className="size-3.5" />
      <span>Pending — sent when you submit the review</span>
      <Button
        size="icon-xs"
        variant="ghost"
        className="ml-auto"
        aria-label="Discard this comment"
        onClick={onRemove}
      >
        <Trash2Icon className="size-3.5" />
      </Button>
    </div>
    <p className="mt-2 whitespace-pre-wrap leading-relaxed">{comment.body}</p>
  </div>
);

export function ReviewThreadCard({
  thread,
  canResolve,
  reference,
  pending,
  fixPending,
  fixLabel,
  onFix,
  onReply,
  canEditComment,
  onEditComment,
  onToggleResolved,
  onReacted,
}: {
  thread: PullRequestReviewThread;
  canResolve: boolean;
  reference: PullRequestRef;
  pending: boolean;
  fixPending: boolean;
  fixLabel: string;
  onFix: () => void;
  onReply: (body: string) => Promise<boolean>;
  canEditComment: (comment: PullRequestThreadComment) => boolean;
  onEditComment: (commentId: string, body: string) => Promise<boolean>;
  onToggleResolved: () => void;
  onReacted: () => void;
}) {
  const [expanded, setExpanded] = useState(!thread.isResolved);
  const [replying, setReplying] = useState(false);
  const [reply, setReply] = useState("");
  const [editingId, setEditingId] = useState<string | null>(null);
  const [savingEdit, setSavingEdit] = useState(false);
  const sendingRef = useRef(false);

  const saveEdit = async (commentId: string, body: string) => {
    if (savingEdit) return;
    setSavingEdit(true);
    const saved = await onEditComment(commentId, body);
    setSavingEdit(false);
    if (saved) setEditingId(null);
  };

  const send = async () => {
    const trimmed = reply.trim();
    if (!trimmed || pending || sendingRef.current) return;
    sendingRef.current = true;
    try {
      if (await onReply(trimmed)) {
        setReply("");
        setReplying(false);
      }
    } finally {
      sendingRef.current = false;
    }
  };

  return (
    <div className={CARD} contentEditable={false} onPointerDown={(e) => e.stopPropagation()}>
      <div className="flex items-center gap-2 text-xs text-muted-foreground">
        {thread.isResolved ? (
          <CheckCircle2Icon className="size-3.5 text-emerald-600 dark:text-emerald-500" />
        ) : (
          <CircleIcon className="size-3.5" />
        )}
        <button
          type="button"
          className="hover:text-foreground"
          aria-expanded={expanded}
          onClick={() => setExpanded((v) => !v)}
        >
          {thread.isResolved ? "Resolved" : "Open"} · {thread.comments.length}{" "}
          {thread.comments.length === 1 ? "comment" : "comments"}
        </button>
        {thread.isOutdated ? <span>outdated</span> : null}
        <Button
          size="xs"
          variant="ghost"
          className="ml-auto"
          disabled={pending || fixPending}
          onClick={onFix}
        >
          <HammerIcon className="size-3" />
          {fixPending ? "Preparing..." : fixLabel}
        </Button>
        {canResolve ? (
          <Button size="xs" variant="ghost" disabled={pending} onClick={onToggleResolved}>
            {thread.isResolved ? "Unresolve" : "Resolve"}
          </Button>
        ) : null}
      </div>

      {expanded ? (
        <>
          <div className="mt-2 space-y-3">
            {thread.comments.map((c) => (
              <article key={c.id} className="group min-w-0">
                <div className="flex items-center gap-2 text-xs text-muted-foreground">
                  <PullRequestActorLabel actor={c.author} className="text-foreground" />
                  <span>{formatRelativeTimeLabel(c.createdAt)}</span>
                </div>
                {editingId === c.id ? (
                  <PullRequestMarkdownEditor
                    className="mt-1"
                    value={c.body}
                    label="Edit comment"
                    saving={savingEdit}
                    onSave={(body) => void saveEdit(c.id, body)}
                    onCancel={() => setEditingId(null)}
                  />
                ) : (
                  <div className="mt-1 flex items-start gap-1">
                    <PullRequestMarkdown className="min-w-0 flex-1 text-sm" text={c.body} />
                    {canEditComment(c) ? (
                      <EditButton label="Edit comment" onClick={() => setEditingId(c.id)} />
                    ) : null}
                  </div>
                )}
                <PullRequestReactionBar
                  className="mt-1.5"
                  reactions={c.reactions ?? []}
                  subjectId={c.id}
                  reference={reference}
                  onRefresh={onReacted}
                />
              </article>
            ))}
          </div>
          {replying ? (
            <div className="mt-2">
              <Textarea
                autoFocus
                size="sm"
                value={reply}
                placeholder="Reply"
                aria-label="Reply to this conversation"
                onChange={(e) => setReply(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Escape") {
                    e.preventDefault();
                    setReplying(false);
                  } else if (isCommentSubmitShortcut(e, reply, pending)) {
                    e.preventDefault();
                    void send();
                  }
                }}
              />
              <div className="mt-2 flex justify-end gap-2">
                <Button size="xs" variant="ghost" onClick={() => setReplying(false)}>
                  Cancel
                </Button>
                <Button size="xs" disabled={pending || !reply.trim()} onClick={() => void send()}>
                  Reply
                </Button>
              </div>
            </div>
          ) : (
            <Button
              size="xs"
              variant="ghost"
              className="mt-2 px-1"
              onClick={() => setReplying(true)}
            >
              Reply
            </Button>
          )}
        </>
      ) : null}
    </div>
  );
}
