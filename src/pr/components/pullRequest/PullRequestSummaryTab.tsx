import {
  ChevronDownIcon,
  ChevronRightIcon,
  HammerIcon,
  MessageSquareIcon,
  SendIcon,
  TagIcon,
  UsersIcon,
} from "lucide-react";
import { type ReactNode, useRef, useState } from "react";
import type {
  PullRequestActor,
  PullRequestComment,
  PullRequestDetailView,
  PullRequestRef,
} from "~/contracts";
import { callPr } from "~/lib/prApi";
import {
  Button,
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
  cn,
  EditButton,
  OrderToggle,
  openLink,
  Textarea,
  Tip,
  toastManager,
} from "../ui";
import { PullRequestMarkdown, PullRequestMarkdownEditor } from "./PullRequestMarkdown";
import { PullRequestReactionBar } from "./PullRequestReactions";
import { PullRequestReviewerPicker } from "./PullRequestReviewerPicker";
import {
  canEditPullRequestChangeRequest,
  canEditPullRequestComment,
  type PullRequestFinding,
  pullRequestFindingKey,
} from "./pullRequestDetail.logic";
import {
  formatRelativeTimeLabel,
  friendlyReviewState,
  Ghost,
  PullRequestActorAvatar,
  PullRequestActorLabel,
  PullRequestCheckStatusIcon,
  pullRequestCheckStatusLabel,
  UnavailableState,
} from "./pullRequestPresentation";

const labelDotColor = (color: string | null) => {
  const hex = color?.trim().replace(/^#/, "") ?? "";
  return /^[0-9a-fA-F]{6}$/.test(hex) ? `#${hex}` : null;
};

const actorTip = (actor: PullRequestActor | null) => {
  const login = actor?.login ?? "ghost";
  return actor?.name && actor.name !== login ? `${actor.name} (@${login})` : login;
};

const CommentAuthor = ({ actor }: { actor: PullRequestActor | null }) => (
  <Tip side="bottom" label={actorTip(actor)}>
    <span className="shrink-0 rounded-full" aria-label={actor?.login ?? "ghost"}>
      <PullRequestActorAvatar actor={actor} />
    </span>
  </Tip>
);

interface CommentEditing {
  canEdit: (comment: PullRequestComment) => boolean;
  editingId: string | null;
  saving: boolean;
  onEdit: (id: string | null) => void;
  onSave: (comment: PullRequestComment, body: string) => void;
}

const CommentBody = ({
  comment,
  editing,
  className,
}: {
  comment: PullRequestComment;
  editing: CommentEditing;
  className?: string;
}) =>
  editing.editingId === comment.id ? (
    <PullRequestMarkdownEditor
      className={className}
      value={comment.body}
      label="Edit comment"
      saving={editing.saving}
      onSave={(body) => editing.onSave(comment, body)}
      onCancel={() => editing.onEdit(null)}
    />
  ) : (
    <div className={cn("flex items-start gap-1", className)}>
      <PullRequestMarkdown className="min-w-0 flex-1" text={comment.body} />
      {editing.canEdit(comment) ? (
        <EditButton label="Edit comment" onClick={() => editing.onEdit(comment.id)} />
      ) : null}
    </div>
  );

function CollapsedComment({
  comment,
  editing,
  label,
  reactionBar,
}: {
  comment: PullRequestComment;
  editing: CommentEditing;
  label: string;
  reactionBar: ReactNode;
}) {
  const [open, setOpen] = useState(false);
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <article className="group rounded-lg border border-border/60 bg-card [contain-intrinsic-block-size:44px] [content-visibility:auto]">
        <CollapsibleTrigger
          className={cn(
            "flex w-full items-center gap-2 p-3 text-left transition-opacity hover:opacity-100",
            open ? "opacity-100" : "opacity-65",
          )}
        >
          <span className="flex min-w-0 flex-1 items-center gap-2 text-xs text-muted-foreground">
            <CommentAuthor actor={comment.author} />
            <span>{formatRelativeTimeLabel(comment.createdAt)}</span>
            <span>{label}</span>
          </span>
          <ChevronDownIcon
            aria-hidden
            className={cn(
              "size-3.5 shrink-0 text-muted-foreground transition-transform",
              open && "rotate-180",
            )}
          />
        </CollapsibleTrigger>
        <CollapsiblePanel>
          {open ? (
            <div className="px-3 pb-3">
              {comment.path ? (
                <p className="truncate text-xs text-muted-foreground" title={comment.path}>
                  {comment.path}
                </p>
              ) : null}
              <CommentBody className="mt-2" comment={comment} editing={editing} />
              {reactionBar}
            </div>
          ) : null}
        </CollapsiblePanel>
      </article>
    </Collapsible>
  );
}

const MetaRow = ({
  icon,
  label,
  children,
}: {
  icon: ReactNode;
  label: string;
  children: ReactNode;
}) => (
  <div className="flex items-center gap-2 py-1.5 text-xs">
    <span className="flex w-24 shrink-0 items-center gap-1.5 text-muted-foreground">
      {icon}
      {label}
    </span>
    <span className="min-w-0 flex-1 text-foreground">{children}</span>
  </div>
);

function Section({
  title,
  count,
  actions,
  children,
}: {
  title: string;
  count?: number;
  actions?: ReactNode;
  children: ReactNode;
}) {
  const [open, setOpen] = useState(true);
  const headingRef = useRef<HTMLDivElement>(null);
  const setOpenAnchored = (nextOpen: boolean) => {
    if (!nextOpen) {
      const h = headingRef.current;
      const section = h?.closest<HTMLElement>("[data-pull-request-summary-section]");
      const scroller = h?.closest<HTMLElement>("[data-pull-request-summary-scroll]");
      if (h && section && scroller) {
        const vTop = scroller.getBoundingClientRect().top;
        const sTop = section.getBoundingClientRect().top;
        if (sTop < vTop && h.getBoundingClientRect().top <= vTop + 1)
          scroller.scrollTop = Math.max(0, scroller.scrollTop + sTop - vTop);
      }
    }
    setOpen(nextOpen);
  };
  return (
    <Collapsible open={open} onOpenChange={setOpenAnchored} data-pull-request-summary-section>
      <div
        ref={headingRef}
        className="sticky top-0 z-10 flex w-full items-center border-t border-border/60 bg-background pr-4"
      >
        <CollapsibleTrigger className="flex min-w-0 flex-1 items-center gap-1.5 px-4 py-3 text-left text-sm font-medium">
          <span>{title}</span>
          <ChevronRightIcon
            aria-hidden
            className={cn(
              "size-3.5 text-muted-foreground transition-transform",
              open && "rotate-90",
            )}
          />
          {count === undefined ? null : (
            <span className="text-xs tabular-nums text-muted-foreground">{count}</span>
          )}
        </CollapsibleTrigger>
        {open ? actions : null}
      </div>
      <CollapsiblePanel>
        <div className="px-4 pb-4">{children}</div>
      </CollapsiblePanel>
    </Collapsible>
  );
}

function CommentComposer({
  reference,
  onCommented,
}: {
  reference: PullRequestRef;
  onCommented: () => void;
}) {
  const [body, setBody] = useState("");
  const [posting, setPosting] = useState(false);

  const submit = async () => {
    const trimmed = body.trim();
    if (!trimmed || posting) return;
    setPosting(true);
    const res = await callPr("comment", { ...reference, body: trimmed });
    setPosting(false);
    if (res._tag === "Failure") {
      toastManager.add({ type: "error", title: "Could not post the comment" });
      return;
    }
    setBody("");
    onCommented();
  };

  return (
    <div className="mt-3 space-y-2">
      <Textarea
        disabled={posting}
        value={body}
        rows={3}
        placeholder="Leave a comment"
        aria-label="Comment on this pull request"
        onChange={(e) => setBody(e.target.value)}
      />
      <div className="flex justify-end">
        <Button size="xs" disabled={!body.trim() || posting} onClick={() => void submit()}>
          <SendIcon className="size-3.5" />
          {posting ? "Posting..." : "Comment"}
        </Button>
      </div>
    </div>
  );
}

const FixBtn = ({
  finding,
  pendingFinding,
  label,
  className,
  onFix,
}: {
  finding: PullRequestFinding;
  pendingFinding: string | null;
  label: string;
  className?: string;
  onFix: (f: PullRequestFinding) => void;
}) => (
  <Button
    size="xs"
    variant="ghost"
    className={cn("shrink-0", className)}
    disabled={pendingFinding !== null}
    onClick={() => onFix(finding)}
  >
    <HammerIcon className="size-3" />
    {pendingFinding === pullRequestFindingKey(finding) ? "Preparing..." : label}
  </Button>
);

const COMMENT_PAGE = 30;

export function PullRequestSummaryTab({
  reference,
  detail,
  activityPending,
  activityError,
  pendingFinding,
  fixFindingLabel,
  fixCheckLabel,
  onFixFinding,
  onRefresh,
}: {
  reference: PullRequestRef;
  detail: PullRequestDetailView;
  activityPending: boolean;
  activityError: string | null;
  pendingFinding: string | null;
  fixFindingLabel: string;
  fixCheckLabel: string;
  onFixFinding: (finding: PullRequestFinding) => void;
  onRefresh: () => void;
}) {
  const [shown, setShown] = useState(COMMENT_PAGE);
  const [commentOrder, setCommentOrder] = useState<"newest" | "oldest">("newest");
  const [editingBody, setEditingBody] = useState(false);
  const [bodySaving, setBodySaving] = useState(false);
  const [editingCommentId, setEditingCommentId] = useState<string | null>(null);
  const [commentSaving, setCommentSaving] = useState(false);

  const recentComments = detail.comments.slice(Math.max(0, detail.comments.length - shown));
  const hiddenCommentCount = detail.comments.length - recentComments.length;
  const visibleComments = commentOrder === "newest" ? recentComments.toReversed() : recentComments;
  const threadByCommentId = new Map(
    detail.reviewThreads.flatMap((t) => t.comments.map((c) => [c.id, t] as const)),
  );

  const saveBody = async (body: string) => {
    if (bodySaving) return;
    setBodySaving(true);
    const res = await callPr("update", { ...reference, body });
    setBodySaving(false);
    if (res._tag === "Failure") {
      toastManager.add({ type: "error", title: "Could not save the description" });
      return;
    }
    setEditingBody(false);
    onRefresh();
  };

  const commentEditing: CommentEditing = {
    canEdit: (c) => canEditPullRequestComment(detail, c),
    editingId: editingCommentId,
    saving: commentSaving,
    onEdit: setEditingCommentId,
    onSave: async (comment, body) => {
      if (commentSaving || comment.kind === "review") return;
      setCommentSaving(true);
      const res = await callPr("updateComment", {
        ...reference,
        commentId: comment.id,
        kind: comment.kind,
        body,
      });
      setCommentSaving(false);
      if (res._tag === "Failure") {
        toastManager.add({ type: "error", title: "Could not save the comment" });
        return;
      }
      setEditingCommentId(null);
      onRefresh();
    },
  };

  return (
    <div className="h-full overflow-y-auto" data-pull-request-summary-scroll>
      <section className="px-4 py-3">
        <MetaRow icon={<UsersIcon className="size-3.5" />} label="Reviewers">
          <span className="flex min-w-0 flex-wrap items-center gap-1.5">
            {detail.reviewers.length === 0 ? (
              <span className="text-muted-foreground">None</span>
            ) : (
              <span className="flex items-center -space-x-1">
                {detail.reviewers.map((actor) => (
                  <Tip key={actor.login} side="bottom" label={actorTip(actor)}>
                    <span
                      className="relative rounded-full hover:z-10"
                      aria-label={actor.name ?? actor.login}
                    >
                      <PullRequestActorLabel
                        actor={actor}
                        className="gap-0 [&>img]:ring-2 [&>img]:ring-background [&>span:first-child]:ring-2 [&>span:first-child]:ring-background [&>span:last-child]:sr-only"
                      />
                    </span>
                  </Tip>
                ))}
              </span>
            )}
            <PullRequestReviewerPicker
              reference={reference}
              allowed={detail.viewerPermissions.requestReviewers}
              onRequested={onRefresh}
            />
          </span>
        </MetaRow>
        {detail.labels.length > 0 ? (
          <MetaRow icon={<TagIcon className="size-3.5" />} label="Labels">
            <span className="flex min-w-0 flex-wrap items-center gap-1">
              {detail.labels.map((label) => {
                const dot = labelDotColor(label.color);
                return (
                  <span
                    key={label.name}
                    className="inline-flex max-w-48 items-center gap-1.5 rounded-full border border-border/70 bg-muted/40 py-0.5 pr-2 pl-1.5 text-xs"
                  >
                    <span
                      aria-hidden
                      className="size-2 shrink-0 rounded-full bg-muted-foreground"
                      {...(dot ? { style: { backgroundColor: dot } } : {})}
                    />
                    <span className="truncate">{label.name}</span>
                  </span>
                );
              })}
            </span>
          </MetaRow>
        ) : null}
        <MetaRow icon={<MessageSquareIcon className="size-3.5" />} label="Comments">
          {activityPending
            ? "Loading conversation…"
            : activityError
              ? "Conversation unavailable"
              : `${detail.commentCount} ${detail.commentCount === 1 ? "comment" : "comments"}`}
        </MetaRow>
      </section>

      <Section title="Description">
        <div className="group">
          {editingBody ? (
            <PullRequestMarkdownEditor
              allowEmpty
              value={detail.body}
              label="Pull request description"
              placeholder="Describe this pull request"
              saving={bodySaving}
              onSave={(body) => void saveBody(body)}
              onCancel={() => setEditingBody(false)}
            />
          ) : (
            <div className="flex items-start gap-1">
              <PullRequestMarkdown
                className="min-w-0 flex-1"
                text={detail.body.trim() ? detail.body : "_No description provided._"}
              />
              {canEditPullRequestChangeRequest(detail) ? (
                <EditButton label="Edit description" onClick={() => setEditingBody(true)} />
              ) : null}
            </div>
          )}
          <PullRequestReactionBar
            className="mt-2"
            reactions={detail.reactions ?? []}
            reference={reference}
            onRefresh={onRefresh}
          />
        </div>
      </Section>

      <Section title="Checks" count={detail.checks.length}>
        {detail.checks.length === 0 ? (
          <p className="text-xs text-muted-foreground">No checks reported.</p>
        ) : (
          <div className="space-y-0.5">
            {detail.checks.map((check, i) => {
              const failing = check.status === "failure" || check.status === "cancelled";
              return (
                <div
                  key={`${i}:${check.name}:${check.url ?? ""}`}
                  className="group flex items-center gap-1 rounded-md pr-1 hover:bg-accent/60"
                >
                  <button
                    type="button"
                    disabled={!check.url}
                    onClick={() => check.url && openLink(check.url)}
                    className={cn(
                      "flex min-w-0 flex-1 items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs",
                      !check.url && "cursor-default",
                    )}
                  >
                    <PullRequestCheckStatusIcon status={check.status} />
                    <span className="min-w-0 flex-1 truncate">{check.name}</span>
                    <span className="shrink-0 text-muted-foreground">
                      {pullRequestCheckStatusLabel(check.status)}
                    </span>
                  </button>
                  {failing ? (
                    <FixBtn
                      finding={{ kind: "check", check }}
                      pendingFinding={pendingFinding}
                      label={fixCheckLabel}
                      onFix={onFixFinding}
                    />
                  ) : null}
                </div>
              );
            })}
          </div>
        )}
      </Section>

      <Section
        title="Comments"
        {...(activityPending || activityError ? {} : { count: detail.commentCount })}
        actions={
          !activityPending && !activityError && detail.comments.length > 0 ? (
            <OrderToggle
              order={commentOrder}
              noun="comments"
              onToggle={() => setCommentOrder((v) => (v === "newest" ? "oldest" : "newest"))}
            />
          ) : null
        }
      >
        {activityPending ? (
          <Ghost kind="conversation" rows={3} />
        ) : activityError ? (
          <UnavailableState
            compact
            title="Could not load pull request activity"
            error={activityError}
            onRetry={onRefresh}
          />
        ) : (
          <>
            {detail.commentsTruncated ? (
              <p className="mb-2 rounded-md border border-amber-500/30 bg-amber-500/5 px-2 py-1.5 text-xs">
                This conversation is longer than this page reads in one go. The most recent{" "}
                {detail.comments.length} are here; open it on the host to read the rest.
              </p>
            ) : null}
            {detail.comments.length === 0 ? (
              <p className="py-2 text-xs text-muted-foreground">No comments yet.</p>
            ) : (
              <div className="space-y-3">
                {hiddenCommentCount > 0 ? (
                  <Button
                    size="sm"
                    variant="outline"
                    className="w-full"
                    onClick={() => setShown((n) => n + COMMENT_PAGE)}
                  >
                    Show {Math.min(hiddenCommentCount, COMMENT_PAGE)} earlier{" "}
                    {hiddenCommentCount === 1 ? "comment" : "comments"}
                  </Button>
                ) : null}
                {visibleComments.map((comment) => {
                  const thread = threadByCommentId.get(comment.id);
                  const reviewState = comment.reviewState?.toLowerCase();
                  const reactionBar = (
                    <PullRequestReactionBar
                      className="mt-2"
                      reactions={comment.reactions ?? []}
                      subjectId={comment.id}
                      reference={reference}
                      onRefresh={onRefresh}
                    />
                  );
                  if (thread?.isResolved || reviewState === "dismissed") {
                    return (
                      <CollapsedComment
                        key={comment.id}
                        comment={comment}
                        editing={commentEditing}
                        label={thread?.isResolved ? "Resolved" : "Approval dismissed"}
                        reactionBar={reactionBar}
                      />
                    );
                  }
                  const finding: PullRequestFinding | null =
                    (comment.kind !== "review" && comment.kind !== "review-comment") ||
                    reviewState === "approved"
                      ? null
                      : thread
                        ? { kind: "thread", thread }
                        : { kind: "comment", comment };
                  return (
                    <article
                      key={comment.id}
                      className="group rounded-lg border border-border/60 bg-card p-3 [contain-intrinsic-block-size:120px] [content-visibility:auto]"
                    >
                      <div className="flex items-start gap-2">
                        <span className="flex min-w-0 flex-1 items-center gap-2 text-xs text-muted-foreground">
                          <CommentAuthor actor={comment.author} />
                          <span>{formatRelativeTimeLabel(comment.createdAt)}</span>
                          {comment.reviewState ? (
                            <span>{friendlyReviewState(comment.reviewState)}</span>
                          ) : null}
                        </span>
                        {finding ? (
                          <FixBtn
                            finding={finding}
                            pendingFinding={pendingFinding}
                            label={fixFindingLabel}
                            className="-mt-1"
                            onFix={onFixFinding}
                          />
                        ) : null}
                      </div>
                      {comment.path ? (
                        <p
                          className="mt-1 truncate text-xs text-muted-foreground"
                          title={comment.path}
                        >
                          {comment.path}
                        </p>
                      ) : null}
                      <CommentBody className="mt-2" comment={comment} editing={commentEditing} />
                      {reactionBar}
                    </article>
                  );
                })}
              </div>
            )}
          </>
        )}
        {detail.viewerPermissions.comment ? (
          <CommentComposer reference={reference} onCommented={onRefresh} />
        ) : null}
      </Section>
    </div>
  );
}
