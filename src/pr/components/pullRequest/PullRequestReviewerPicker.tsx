import { CheckIcon, UserPlusIcon } from "lucide-react";
import { useState } from "react";
import type { PullRequestRef, PullRequestReviewerCandidate } from "~/contracts";
import { callPr, usePrQuery } from "~/lib/prApi";
import { Button, Input, Menu, MenuPopup, MenuTrigger, Tip, toastManager } from "../ui";
import { readableFailure } from "./pullRequestDetail.logic";
import { Ghost, PullRequestActorLabel } from "./pullRequestPresentation";

export function PullRequestReviewerPicker({
  reference,
  allowed,
  onRequested,
}: {
  reference: PullRequestRef;
  allowed: boolean;
  onRequested: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [pending, setPending] = useState<string | null>(null);
  const candidatesQuery = usePrQuery("reviewerCandidates", open ? reference : null);
  const needle = query.toLowerCase();
  const candidates = (candidatesQuery.data?.candidates ?? []).filter(
    (e) =>
      !needle ||
      e.login.toLowerCase().includes(needle) ||
      (e.name ?? "").toLowerCase().includes(needle),
  );

  const toggle = async (c: PullRequestReviewerCandidate) => {
    if (pending !== null) return;
    setPending(c.id);
    const res = await callPr("requestReviewers", {
      ...reference,
      reviewers: [{ id: c.id, kind: c.kind }],
      requested: !c.isRequested,
    });
    setPending(null);
    if (res._tag === "Failure") {
      toastManager.add({
        type: "error",
        title: c.isRequested
          ? `Could not take back the review request to ${c.login}`
          : `Could not ask ${c.login} for a review`,
        description: readableFailure(
          res.error,
          "The host refused it. Check that you have write access on this repository, and that they still have access to it.",
        ),
      });
      return;
    }
    toastManager.add({
      type: "success",
      title: c.isRequested
        ? `Review request to ${c.login} taken back`
        : `Review requested from ${c.login}`,
    });
    onRequested();
    candidatesQuery.refresh();
  };

  const trigger = (
    <Button size="icon-xs" variant="ghost" disabled={!allowed} aria-label="Request a review">
      <UserPlusIcon className="size-3.5" />
    </Button>
  );

  if (!allowed) {
    return (
      <Tip side="bottom" label="Asking someone to review needs write access on this repository">
        {trigger}
      </Tip>
    );
  }

  return (
    <Menu open={open} onOpenChange={setOpen}>
      <MenuTrigger render={trigger} />
      <MenuPopup align="start" side="bottom" className="w-72 p-0">
        <div className="border-b border-border/60 p-2">
          <Input
            autoFocus
            value={query}
            onChange={(e) => setQuery(e.currentTarget.value)}
            placeholder="Search people with access"
            aria-label="Search people with access"
            size="compact"
          />
        </div>
        <div className="max-h-72 overflow-y-auto p-1">
          {candidatesQuery.isPending ? (
            <Ghost kind="people" rows={4} />
          ) : candidatesQuery.error !== null ? (
            <p className="p-2 text-xs text-muted-foreground">
              The people with access could not be read. {candidatesQuery.error}
            </p>
          ) : candidates.length === 0 ? (
            <p className="p-2 text-xs text-muted-foreground">
              {query
                ? "Nobody with access matches that."
                : "Nobody else has access to this repository."}
            </p>
          ) : (
            candidates.map((c) => (
              <button
                key={`${c.kind}:${c.id}`}
                type="button"
                disabled={pending !== null}
                onClick={() => void toggle(c)}
                className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs hover:bg-accent/60 disabled:opacity-60"
              >
                <PullRequestActorLabel actor={c} className="min-w-0 flex-1 truncate" />
                {c.kind === "team" ? (
                  <span className="shrink-0 text-muted-foreground">team</span>
                ) : null}
                {c.isRequested ? (
                  <CheckIcon aria-label="Already asked" className="size-3.5 shrink-0" />
                ) : null}
              </button>
            ))
          )}
          {candidatesQuery.data?.truncated ? (
            <p className="px-2 py-1.5 text-xs text-muted-foreground">
              This repository has more people with access than are listed here. Ask for the rest on
              the host.
            </p>
          ) : null}
        </div>
      </MenuPopup>
    </Menu>
  );
}
