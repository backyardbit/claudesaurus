import { SmilePlusIcon } from "lucide-react";
import { useState } from "react";
import type { PullRequestReaction, PullRequestReactionContent, PullRequestRef } from "~/contracts";
import { callPr } from "~/lib/prApi";
import { cn, Popover, PopoverPopup, PopoverTrigger, Tip, toastManager } from "../ui";

const REACTIONS: ReadonlyArray<readonly [PullRequestReactionContent, string, string]> = [
  ["thumbs-up", "👍", "thumbs up"],
  ["thumbs-down", "👎", "thumbs down"],
  ["laugh", "😄", "laugh"],
  ["hooray", "🎉", "hooray"],
  ["confused", "😕", "confused"],
  ["heart", "❤️", "heart"],
  ["rocket", "🚀", "rocket"],
  ["eyes", "👀", "eyes"],
];
const REACTION_INFO = new Map(REACTIONS.map(([k, emoji, name]) => [k, { emoji, name }] as const));
const PILL =
  "inline-flex h-6 shrink-0 items-center gap-1 rounded-full border px-2 text-xs outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring";
const EMPTY: ReadonlyMap<PullRequestReactionContent, boolean> = new Map();

function reactionTooltip(r: PullRequestReaction): string {
  const names =
    r.viewerHasReacted && r.actors.length < r.count ? ["You", ...r.actors] : [...r.actors];
  const shown = names.slice(0, Math.min(3, r.count));
  const others = Math.max(0, r.count - shown.length);
  const parts = [...shown];
  if (others > 0) {
    const word =
      shown.length > 0 ? (others === 1 ? "other" : "others") : others === 1 ? "person" : "people";
    parts.push(`${others} ${word}`);
  }
  const joined =
    parts.length <= 2
      ? parts.join(" and ")
      : `${parts.slice(0, -1).join(", ")}, and ${parts.at(-1)}`;
  return `${joined} reacted with ${REACTION_INFO.get(r.content)!.name} emoji`;
}

function applyPending(
  reactions: ReadonlyArray<PullRequestReaction>,
  pending: ReadonlyMap<PullRequestReactionContent, boolean>,
) {
  if (pending.size === 0) return reactions;
  const byContent = new Map(reactions.map((r) => [r.content, r] as const));
  for (const [content, reacted] of pending) {
    const cur = byContent.get(content);
    if (!cur) {
      if (reacted)
        byContent.set(content, { content, count: 1, actors: [], viewerHasReacted: true });
    } else if (cur.viewerHasReacted !== reacted) {
      const count = cur.count + (reacted ? 1 : -1);
      if (count <= 0) byContent.delete(content);
      else byContent.set(content, { ...cur, count, viewerHasReacted: reacted });
    }
  }
  return REACTIONS.flatMap(([k]) => byContent.get(k) ?? []);
}

export function PullRequestReactionBar({
  reactions,
  subjectId,
  reference,
  onRefresh,
  className,
}: {
  readonly reactions: ReadonlyArray<PullRequestReaction>;
  readonly subjectId?: string;
  readonly reference: PullRequestRef;
  readonly onRefresh: () => void;
  readonly className?: string;
}) {
  const [pickerOpen, setPickerOpen] = useState(false);
  const [pending, setPending] = useState({ signature: "", values: EMPTY });
  const signature = reactions
    .map((r) => `${r.content}:${r.count}:${r.viewerHasReacted ? 1 : 0}`)
    .join(" ");
  const values = pending.signature === signature ? pending.values : EMPTY;
  const shown = applyPending(reactions, values);

  const toggle = async (content: PullRequestReactionContent, reacted: boolean) => {
    setPending({ signature, values: new Map([...values, [content, reacted]]) });
    const res = await callPr("setReaction", {
      ...reference,
      ...(subjectId === undefined ? {} : { subjectId }),
      content,
      reacted,
    });
    if (res._tag === "Failure") {
      setPending((cur) => {
        const next = new Map(cur.values);
        next.delete(content);
        return { signature: cur.signature, values: next };
      });
      toastManager.add({ type: "error", title: "The reaction could not be saved" });
      return;
    }
    onRefresh();
  };

  return (
    <div className={cn("flex flex-wrap items-center gap-1", className)}>
      {shown.map((r) => {
        const info = REACTION_INFO.get(r.content)!;
        return (
          <Tip key={r.content} label={reactionTooltip(r)}>
            <button
              type="button"
              aria-pressed={r.viewerHasReacted}
              aria-label={`${info.name}, ${r.count}`}
              className={cn(
                PILL,
                "hover:border-primary/60",
                r.viewerHasReacted
                  ? "border-primary/60 bg-primary/10 text-foreground"
                  : "border-border/70 bg-muted/40 text-muted-foreground",
              )}
              onClick={() => void toggle(r.content, !r.viewerHasReacted)}
            >
              <span aria-hidden>{info.emoji}</span>
              <span className="tabular-nums">{r.count}</span>
            </button>
          </Tip>
        );
      })}
      <Popover open={pickerOpen} onOpenChange={setPickerOpen}>
        <PopoverTrigger
          render={
            <button
              type="button"
              aria-label="Add a reaction"
              className={cn(
                PILL,
                "border-border/70 px-1.5 text-muted-foreground hover:border-primary/60 hover:text-foreground",
                shown.length === 0 &&
                  !pickerOpen &&
                  "opacity-0 group-focus-within:opacity-100 group-hover:opacity-100 focus-visible:opacity-100",
              )}
            />
          }
        >
          <SmilePlusIcon aria-hidden className="size-3.5" />
        </PopoverTrigger>
        <PopoverPopup align="start" className="w-auto" side="top" viewportClassName="p-2">
          <div className="flex items-center gap-0.5">
            {REACTIONS.map(([content, emoji, name]) => {
              const reacted = shown.find((r) => r.content === content)?.viewerHasReacted ?? false;
              return (
                <button
                  key={content}
                  type="button"
                  aria-pressed={reacted}
                  aria-label={name}
                  className={cn(
                    "flex size-7 items-center justify-center rounded-md text-base outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring",
                    reacted && "bg-primary/10",
                  )}
                  onClick={() => {
                    setPickerOpen(false);
                    void toggle(content, !reacted);
                  }}
                >
                  <span aria-hidden>{emoji}</span>
                </button>
              );
            })}
          </div>
        </PopoverPopup>
      </Popover>
    </div>
  );
}
