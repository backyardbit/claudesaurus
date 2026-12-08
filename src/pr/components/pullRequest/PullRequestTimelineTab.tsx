import {
  ChevronDownIcon,
  ExternalLinkIcon,
  FileCode2Icon,
  GitCommitHorizontalIcon,
  GitMergeIcon,
  GitPullRequestClosedIcon,
  GitPullRequestIcon,
  MessageSquareIcon,
} from "lucide-react";
import { type ReactNode, useState } from "react";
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
  openLink,
  toastManager,
} from "../ui";
import { PullRequestMarkdown, PullRequestMarkdownEditor } from "./PullRequestMarkdown";
import { PullRequestReactionBar } from "./PullRequestReactions";
import {
  buildPullRequestTimeline,
  canEditPullRequestComment,
  groupPullRequestTimelineConversations,
  type PullRequestTimelineEvent,
} from "./pullRequestDetail.logic";
import {
  formatRelativeTimeLabel,
  friendlyReviewState,
  PullRequestActorAvatar,
  PullRequestDiffStat,
  PullRequestMetaLine,
} from "./pullRequestPresentation";

const ROW = "relative mb-5 pl-12 [contain-intrinsic-block-size:48px] [content-visibility:auto]";

const ActorMarker = ({
  actors,
  className,
  fallback,
  muted = false,
}: {
  actors: ReadonlyArray<PullRequestActor>;
  className?: string;
  fallback: ReactNode;
  muted?: boolean;
}) => (
  <span
    className={cn(
      "absolute top-1/2 left-0 z-10 flex size-8 -translate-y-1/2 items-center justify-center bg-background",
      className,
    )}
  >
    {actors[0] ? (
      <PullRequestActorAvatar
        actor={actors[0]}
        className={cn(
          "size-7 bg-muted text-[9px] transition-opacity",
          muted && "opacity-45 grayscale",
        )}
      />
    ) : (
      <span className="flex size-7 items-center justify-center bg-background text-muted-foreground">
        {fallback}
      </span>
    )}
  </span>
);

function ConversationCard({
  event,
  editable,
  reference,
  onRefresh,
}: {
  event: PullRequestTimelineEvent;
  editable: PullRequestComment | null;
  reference: PullRequestRef;
  onRefresh: () => void;
}) {
  const [editing, setEditing] = useState(false);
  const [saving, setSaving] = useState(false);

  const save = async (body: string) => {
    if (!editable || saving || editable.kind === "review") return;
    setSaving(true);
    const res = await callPr("updateComment", {
      ...reference,
      commentId: editable.id,
      kind: editable.kind,
      body,
    });
    setSaving(false);
    if (res._tag === "Failure") {
      toastManager.add({ type: "error", title: "Could not save the comment" });
      return;
    }
    setEditing(false);
    onRefresh();
  };

  return (
    <article className="group py-2">
      <div className="flex min-w-0 items-start gap-2 px-2">
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1 text-xs">
            <span className="font-semibold text-foreground">{event.actor?.login ?? "ghost"}</span>
            <span className="text-muted-foreground">{event.title}</span>
            {event.reviewState ? (
              <span className="text-[10px] font-medium text-muted-foreground">
                {friendlyReviewState(event.reviewState)}
              </span>
            ) : null}
          </div>
          <PullRequestMetaLine className="mt-1 flex-wrap text-[11px] text-muted-foreground">
            <span>{formatRelativeTimeLabel(event.at)}</span>
            {event.path ? (
              <span className="inline-flex min-w-0 items-center gap-1">
                <FileCode2Icon aria-hidden className="size-3 shrink-0" />
                <span className="truncate">{event.path}</span>
              </span>
            ) : null}
          </PullRequestMetaLine>
        </div>
        {editable && !editing ? (
          <EditButton label="Edit comment" className="-mt-1" onClick={() => setEditing(true)} />
        ) : null}
        {event.url ? (
          <Button
            size="icon-xs"
            variant="ghost"
            className="-mt-1 -mr-1 shrink-0 text-muted-foreground"
            aria-label="Open activity on host"
            onClick={() => openLink(event.url!)}
          >
            <ExternalLinkIcon className="size-3" />
          </Button>
        ) : null}
      </div>
      {editing && editable ? (
        <div className="px-2 pt-3 pb-2">
          <PullRequestMarkdownEditor
            value={editable.body}
            label="Edit comment"
            saving={saving}
            onSave={(body) => void save(body)}
            onCancel={() => setEditing(false)}
          />
        </div>
      ) : event.body ? (
        <div className="mt-3 px-2 pb-2">
          <PullRequestMarkdown text={event.body} />
        </div>
      ) : null}
      <div className="px-2 pb-2">
        <PullRequestReactionBar
          reactions={event.reactions}
          subjectId={event.id}
          reference={reference}
          onRefresh={onRefresh}
        />
      </div>
    </article>
  );
}

function ConversationGroup({
  events,
  editable,
  reference,
  onRefresh,
}: {
  events: ReadonlyArray<PullRequestTimelineEvent>;
  editable: ReadonlyMap<string, PullRequestComment>;
  reference: PullRequestRef;
  onRefresh: () => void;
}) {
  const [open, setOpen] = useState(false);
  const first = events[0];
  if (!first) return null;
  const actors = [
    ...new Map(
      events.flatMap((e) => (e.actor ? [[e.actor.login, e.actor] as const] : [])),
    ).values(),
  ];
  return (
    <div className={ROW}>
      <ActorMarker
        actors={actors}
        className="top-6"
        fallback={<MessageSquareIcon className="size-3.5" />}
        muted={!open}
      />
      <Collapsible open={open} onOpenChange={setOpen}>
        <CollapsibleTrigger
          className={cn(
            "flex w-full min-w-0 items-center gap-3 py-2 text-left transition-opacity hover:opacity-100",
            open ? "text-foreground opacity-100" : "text-muted-foreground opacity-55",
          )}
        >
          <span className="min-w-0 flex-1">
            <span className="block text-xs font-semibold">
              {events.length.toLocaleString()} {events.length === 1 ? "comment" : "comments"}
            </span>
            <span className="block truncate text-[10px] text-muted-foreground">
              {actors.length.toLocaleString()} {actors.length === 1 ? "author" : "authors"} ·{" "}
              {formatRelativeTimeLabel(first.at)}
            </span>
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
            <div className="mt-1 space-y-1">
              {events.map((event) => (
                <ConversationCard
                  key={event.id}
                  event={event}
                  editable={editable.get(event.id) ?? null}
                  reference={reference}
                  onRefresh={onRefresh}
                />
              ))}
            </div>
          ) : null}
        </CollapsiblePanel>
      </Collapsible>
    </div>
  );
}

const LIFECYCLE = {
  opened: { Icon: GitPullRequestIcon, label: "Pull request opened" },
  merged: { Icon: GitMergeIcon, label: "Pull request merged" },
  closed: { Icon: GitPullRequestClosedIcon, label: "Pull request closed" },
} as const;

export function PullRequestTimelineTab({
  detail,
  reference,
  order,
  onOpenCommit,
  onRefresh,
}: {
  detail: PullRequestDetailView;
  reference: PullRequestRef;
  order: "newest" | "oldest";
  onOpenCommit: (oid: string) => void;
  onRefresh: () => void;
}) {
  const events = buildPullRequestTimeline(detail);
  const editable = new Map(
    detail.comments
      .filter((c) => canEditPullRequestComment(detail, c))
      .map((c) => [c.id, c] as const),
  );
  const rows = groupPullRequestTimelineConversations(
    order === "newest" ? events : events.toReversed(),
  );

  return (
    <div className="h-full overflow-y-auto px-4 py-5">
      <div className="relative mx-auto max-w-3xl">
        <span aria-hidden className="absolute top-1 bottom-5 left-[15px] w-px bg-border/45" />
        {rows.map((row) => {
          if (row.kind === "comments") {
            return (
              <ConversationGroup
                key={`comments:${row.events[0]?.id ?? "empty"}`}
                events={row.events}
                editable={editable}
                reference={reference}
                onRefresh={onRefresh}
              />
            );
          }
          const { event } = row;
          if (event.kind === "commit") {
            return (
              <button
                key={event.id}
                type="button"
                className={cn(
                  "group block w-full rounded-sm text-left outline-none focus-visible:ring-2 focus-visible:ring-ring",
                  ROW,
                )}
                aria-label={`View commit ${event.id}`}
                onClick={() => onOpenCommit(event.id)}
              >
                <ActorMarker
                  actors={event.commitAuthors}
                  fallback={<GitCommitHorizontalIcon className="size-3.5" />}
                />
                <div className="flex min-w-0 items-center gap-2.5 py-1.5">
                  <div className="min-w-0 flex-1">
                    <div className="truncate text-xs font-semibold text-foreground transition-colors group-hover:text-primary">
                      {event.body ?? "Untitled commit"}
                    </div>
                    <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[10px] text-muted-foreground">
                      <code className="font-mono">{event.id.slice(0, 7)}</code>
                      <span>{formatRelativeTimeLabel(event.at)}</span>
                    </div>
                  </div>
                  {event.additions !== null && event.deletions !== null ? (
                    <PullRequestDiffStat
                      additions={event.additions}
                      deletions={event.deletions}
                      className="ml-auto shrink-0 font-mono text-[10px]"
                    />
                  ) : null}
                </div>
              </button>
            );
          }
          const { Icon, label } =
            LIFECYCLE[event.kind === "opened" || event.kind === "merged" ? event.kind : "closed"];
          return (
            <div key={event.id} className={ROW}>
              <ActorMarker actors={[]} fallback={<Icon className="size-3.5" />} />
              <div className="py-1.5 text-xs">
                <div className="flex flex-wrap items-center gap-1.5 font-semibold text-foreground">
                  {event.actor ? <span>{event.actor.login}</span> : null}
                  <span>{label}</span>
                </div>
                <div className="mt-0.5 text-[11px] text-muted-foreground">
                  {formatRelativeTimeLabel(event.at)}
                </div>
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
