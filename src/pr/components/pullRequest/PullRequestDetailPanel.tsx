import {
  ArrowLeftIcon,
  ArrowUpRightIcon,
  BookOpenIcon,
  ChevronDownIcon,
  CircleDotIcon,
  FileDiffIcon,
  FolderGit2Icon,
  GitBranchIcon,
  GitCommitHorizontalIcon,
  GitMergeIcon,
  GitPullRequestClosedIcon,
  GitPullRequestDraftIcon,
  GitPullRequestIcon,
  HammerIcon,
  LinkIcon,
  MessageCircleQuestionIcon,
  MessageSquareIcon,
  MoreHorizontalIcon,
  RefreshCwIcon,
  TriangleAlertIcon,
} from "lucide-react";
import {
  lazy,
  type ReactNode,
  type RefObject,
  Suspense,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import type {
  PullRequestAction,
  PullRequestMergeMethod,
  PullRequestRef,
  PullRequestUpdateMethod,
} from "~/contracts";
import { callPr, prBridge, refreshAllQueries, usePrQuery, useRefreshOnFocus } from "~/lib/prApi";
import { formatReviewCommentFence, type ReviewCommentContext } from "~/reviewCommentContext";
import { PR_FRAME_REQUEST, type PrTabState } from "../../../shared/prFrame";
import {
  Button,
  ConfirmDialog,
  cn,
  EditButton,
  Input,
  Menu,
  MenuDescItem,
  MenuItem,
  MenuPopup,
  MenuSeparator,
  MenuTrigger,
  OrderToggle,
  openLink,
  Popover,
  PopoverPopup,
  PopoverTrigger,
  toastManager,
  useCopyToClipboard,
} from "../ui";
import type { PullRequestAskSelectionInput } from "./PullRequestCodeTab";
import { PullRequestSummaryTab } from "./PullRequestSummaryTab";
import { PullRequestTimelineTab } from "./PullRequestTimelineTab";
import {
  buildAskAboutLinesHandoff,
  buildAskAboutPullRequestHandoff,
  buildExplainPullRequestHandoff,
  buildFixFindingHandoff,
  buildFixFindingsHandoff,
  buildResolveConflictsPrompt,
  canEditPullRequestChangeRequest,
  type PullRequestFinding,
  pullRequestFindingKey,
  pullRequestHandoffLabels,
  readableFailure,
  resolveBaseFreshness,
} from "./pullRequestDetail.logic";
import {
  formatRelativeTimeLabel,
  Ghost,
  PullRequestActorLabel,
  PullRequestChecksPopover,
  PullRequestDiffStat,
  PullRequestMetaLine,
  pullRequestChecksState,
  pullRequestStateToneClass,
  summarizePullRequestChecks,
  UnavailableState,
} from "./pullRequestPresentation";

type DetailTab = "summary" | "timeline" | "code";
type ConfirmAction = "merge" | "close" | "enable-auto-merge";

const ACTION_COPY: Record<PullRequestAction, readonly [string, string, string]> = {
  merge: [
    "Pull request merged",
    "Could not merge this pull request",
    "The host refused the merge. Check that you have write access, that the checks it requires have passed, and that the branch is not conflicting.",
  ],
  ready: [
    "Marked ready for review",
    "Could not mark this ready for review",
    "The host refused it. Check that you have write access to this repository.",
  ],
  draft: [
    "Converted to draft",
    "Could not convert this to a draft",
    "The host refused it. Check that you have write access to this repository.",
  ],
  close: [
    "Pull request closed",
    "Could not close this pull request",
    "The host refused it. Check that you have write access, or that you opened it.",
  ],
  reopen: [
    "Pull request reopened",
    "Could not reopen this pull request",
    "The host refused it. Check that you have write access, and that the branch still exists.",
  ],
  "update-branch": [
    "Branch updated with the base branch",
    "Could not update this branch",
    "The host refused it. Check that you have write access to the branch — one from a fork also needs its author to allow edits from maintainers — and that it does not conflict with the base.",
  ],
  "enable-auto-merge": [
    "Auto-merge turned on — merges as soon as this is ready, sooner if it already is",
    "Could not turn on auto-merge",
    "The host refused it. Check that this repository allows auto-merge, that you have write access, and that there is something left for it to wait on.",
  ],
  "disable-auto-merge": [
    "Auto-merge turned off",
    "Could not turn off auto-merge",
    "The host refused it. Check that you have write access, and that the merge has not already happened.",
  ],
};

const REBASE_HINT =
  "The host refused it. A rebase stops at the first commit that does not apply cleanly; updating with a merge commit may still work.";
const MERGE_METHODS: ReadonlyArray<PullRequestMergeMethod> = ["merge", "squash", "rebase"];
const TABS: ReadonlyArray<readonly [DetailTab, string]> = [
  ["summary", "Summary"],
  ["timeline", "Timeline"],
  ["code", "Code"],
];
const BADGE =
  "inline-flex shrink-0 items-center justify-center whitespace-nowrap border border-transparent font-medium";

const loadCodeTab = () => import("./PullRequestCodeTab");
const PullRequestCodeTab = lazy(loadCodeTab);

const CollapseRow = ({
  open,
  innerRef,
  children,
}: {
  open: boolean;
  innerRef: RefObject<HTMLDivElement>;
  children: ReactNode;
}) => (
  <div
    className={cn(
      "col-span-2 grid",
      open
        ? "grid-rows-[1fr]"
        : "grid-rows-[0fr] transition-[grid-template-rows] duration-200 ease-out motion-reduce:transition-none",
    )}
  >
    <div
      ref={innerRef}
      className={cn(
        "min-h-0 overflow-hidden",
        open
          ? "opacity-100 transition-opacity duration-200 ease-out motion-reduce:transition-none"
          : "opacity-0",
      )}
      inert={open ? undefined : ""}
    >
      {children}
    </div>
  </div>
);

function BaseFreshnessWarning({
  baseBranch,
  freshness,
  pending,
  onUpdate,
  iconClassName,
}: {
  baseBranch: string;
  freshness: { behindBy: number | null; methods: ReadonlyArray<PullRequestUpdateMethod> };
  pending: boolean;
  onUpdate: (method: PullRequestUpdateMethod) => void;
  iconClassName?: string;
}) {
  const behind =
    freshness.behindBy === null
      ? ""
      : ` by ${freshness.behindBy.toLocaleString()} ${freshness.behindBy === 1 ? "commit" : "commits"}`;
  const summary = `This branch is out-of-date with ${baseBranch}${behind}.`;
  return (
    <Popover>
      <PopoverTrigger
        openOnHover
        delay={0}
        closeDelay={120}
        render={
          <button
            type="button"
            aria-label={summary}
            className="inline-flex shrink-0 cursor-help items-center rounded-sm text-amber-600 outline-none focus-visible:ring-2 focus-visible:ring-ring"
          />
        }
      >
        <TriangleAlertIcon aria-hidden className={cn("size-3.5", iconClassName)} />
      </PopoverTrigger>
      <PopoverPopup
        align="start"
        side="bottom"
        className="max-w-80"
        viewportClassName="px-3 py-2.5"
      >
        <p className="text-xs text-foreground">{summary}</p>
        <p className="mt-0.5 text-xs text-muted-foreground">Changes can be cleanly merged.</p>
        {freshness.methods.length > 0 ? (
          <span className="mt-2 flex flex-wrap items-center gap-1.5">
            {freshness.methods.map((method) => (
              <Button
                key={method}
                size="xs"
                variant="outline"
                disabled={pending}
                onClick={() => onUpdate(method)}
              >
                <GitMergeIcon aria-hidden className="size-3" />
                {method === "rebase" ? "Update with rebase" : "Update branch"}
              </Button>
            ))}
          </span>
        ) : null}
      </PopoverPopup>
    </Popover>
  );
}

export function PullRequestDetailPanel({
  reference,
  openedFromChat,
  embedded = false,
}: {
  reference: PullRequestRef;
  openedFromChat: boolean;
  embedded?: boolean;
}) {
  const [tab, setTab] = useState<DetailTab>("summary");
  const [timelineOrder, setTimelineOrder] = useState<"newest" | "oldest">("newest");
  const [selectedCodeCommitOid, setSelectedCodeCommitOid] = useState<string | null>(null);
  const [mountedTabs, setMountedTabs] = useState<ReadonlySet<DetailTab>>(
    () => new Set(["summary"]),
  );
  const [condensed, setCondensed] = useState(false);
  const [mergeMethod, setMergeMethod] = useState<PullRequestMergeMethod>("merge");
  const [confirmAction, setConfirmAction] = useState<ConfirmAction | null>(null);
  const [handoff, setHandoff] = useState<string | null>(null);
  const [refreshToken, setRefreshToken] = useState(0);
  const [pendingAction, setPendingAction] = useState<PullRequestAction | null>(null);
  const [titleDraft, setTitleDraft] = useState<string | null>(null);
  const [titleSaving, setTitleSaving] = useState(false);

  const chromeStateByTab = useRef<Partial<Record<DetailTab, boolean>>>({});
  const scrollerRef = useRef<HTMLElement | null>(null);
  const foldRef = useRef<HTMLDivElement | null>(null);
  const condensedRowRef = useRef<HTMLDivElement | null>(null);
  const compensationRef = useRef<number | null>(null);

  useEffect(() => {
    setMountedTabs((prev) => (prev.has(tab) ? prev : new Set(prev).add(tab)));
    setCondensed(chromeStateByTab.current[tab] ?? false);
  }, [tab]);

  useLayoutEffect(() => {
    if (compensationRef.current === null) return;
    const delta = compensationRef.current;
    compensationRef.current = null;
    if (scrollerRef.current)
      scrollerRef.current.scrollTop = Math.max(0, scrollerRef.current.scrollTop + delta);
  }, [condensed]);

  useEffect(() => void loadCodeTab(), []);

  const { copyToClipboard: copyBranch, isCopied: isBranchCopied } = useCopyToClipboard(1600);
  const detailQuery = usePrQuery("detail", reference);
  const activityQuery = usePrQuery("activity", reference);
  usePrQuery("diff", reference);
  const coreDetail = detailQuery.data;
  const activity = activityQuery.data;

  const detail = useMemo(
    () =>
      coreDetail === null
        ? null
        : {
            ...coreDetail,
            author: activity?.author ?? coreDetail.author,
            reviewers: activity?.reviewers ?? coreDetail.reviewers,
            comments: activity?.comments ?? [],
            commentCount: activity?.commentCount ?? 0,
            commentsTruncated: activity?.commentsTruncated ?? false,
            reviewThreads: activity?.reviewThreads ?? [],
            commits: activity?.commits ?? [],
            reactions: activity?.reactions ?? [],
          },
    [activity, coreDetail],
  );
  const activityPending = activityQuery.isPending && activity === null;
  const activityError = activity === null ? activityQuery.error : null;

  useEffect(() => {
    if (!embedded || !coreDetail) return;
    const state: PrTabState =
      coreDetail.state === "merged"
        ? "merged"
        : coreDetail.state === "closed"
          ? "closed"
          : coreDetail.isDraft
            ? "draft"
            : "open";
    window.parent.postMessage({ channel: PR_FRAME_REQUEST, op: "state", reference, state }, "*");
  }, [embedded, coreDetail, reference]);

  const refreshDetail = useCallback(() => {
    detailQuery.refresh();
    activityQuery.refresh();
  }, [activityQuery.refresh, detailQuery.refresh]);
  useRefreshOnFocus(refreshDetail);

  const refreshFromHost = () => {
    refreshAllQueries();
    setRefreshToken((t) => t + 1);
  };

  const actionPending = pendingAction !== null;

  const perform = async (
    action: PullRequestAction,
    method?: PullRequestMergeMethod,
    updateMethod?: PullRequestUpdateMethod,
  ) => {
    if (actionPending) return;
    setPendingAction(action);
    const res = await callPr("runAction", {
      ...reference,
      action,
      ...(method ? { mergeMethod: method } : {}),
      ...(updateMethod ? { updateMethod } : {}),
    });
    setPendingAction(null);
    const [okTitle, errTitle, defaultHint] = ACTION_COPY[action];
    if (res._tag === "Failure") {
      toastManager.add({
        type: "error",
        title: errTitle,
        description: readableFailure(
          res.error,
          updateMethod === "rebase" ? REBASE_HINT : defaultHint,
        ),
      });
      return;
    }
    toastManager.add({ type: "success", title: okTitle });
    if (action === "update-branch") refreshFromHost();
    else refreshDetail();
  };

  const saveTitle = async (next: string) => {
    const title = next.trim();
    if (!detail || titleSaving) return;
    if (!title || title === detail.title) return setTitleDraft(null);
    setTitleSaving(true);
    const res = await callPr("update", { ...reference, title });
    setTitleSaving(false);
    if (res._tag === "Failure") {
      toastManager.add({
        type: "error",
        title: "The title could not be saved",
        description: readableFailure(res.error, "The host refused the new title."),
      });
      return;
    }
    setTitleDraft(null);
    refreshDetail();
  };

  const handoffLabels = pullRequestHandoffLabels(openedFromChat);
  const startHandoff = async (
    kind: string,
    task: { prompt: string; reviewComments?: ReadonlyArray<ReviewCommentContext> } | null,
    requestedCheckout: "worktree" | "local" | null = "worktree",
  ) => {
    if (!detail || handoff !== null) return;
    const checkout = openedFromChat && task !== null ? null : requestedCheckout;
    setHandoff(kind);
    const toastId = toastManager.add({
      type: "loading",
      title: checkout === null ? "Opening a chat..." : "Preparing the pull request checkout...",
    });
    let prompt: string | null = null;
    if (task !== null) {
      const ctx = (task.reviewComments ?? []).map((c) =>
        c.diff.trim()
          ? `${c.text.trim()}\n\n${formatReviewCommentFence(c.fenceLanguage ?? "diff", c.diff)}`
          : c.text.trim(),
      );
      const head = task.prompt.trim();
      const text = [head, ...ctx].filter(Boolean).join("\n\n");
      prompt = head ? text : `${text}\n\n`;
    }
    try {
      const opened = await prBridge().handoff({ reference, prompt, checkout });
      toastManager.update(
        toastId,
        opened.chat === "opened-from"
          ? {
              type: "success",
              title: "Added to the composer",
              description: "The task is in the chat's composer — read it over, then send.",
            }
          : {
              type: opened.isOnPullRequestHead ? "success" : "warning",
              title: opened.isOnPullRequestHead
                ? task === null
                  ? "Checked out"
                  : "Opened a chat"
                : "Checked out, but not on the latest commits",
              description: opened.isOnPullRequestHead
                ? task === null
                  ? `On \`${opened.branch}\`, with a chat open in ${opened.cwd}.`
                  : "The task is in the composer — read it over, then send."
                : "The checkout could not be moved onto the pull request's latest commits, so the code there is older than the pull request. Uncommitted work or local commits keep it where it is.",
            },
      );
    } catch (error) {
      toastManager.update(toastId, {
        type: "error",
        title: checkout === null ? "Could not open a chat" : "Could not check out the pull request",
        description: error instanceof Error ? error.message : String(error),
      });
    } finally {
      setHandoff(null);
    }
  };

  const allowedMergeMethods = detail
    ? MERGE_METHODS.filter((m) => detail.mergeCapabilities[m])
    : [];
  const selectedMergeMethod = allowedMergeMethods.includes(mergeMethod)
    ? mergeMethod
    : (allowedMergeMethods[0] ?? "merge");
  const conflicting = detail?.state === "open" && detail.mergeability === "conflicting";
  const autoMergeArmed = detail?.state === "open" && detail.autoMergeEnabled === true;
  const freshness = detail ? resolveBaseFreshness(detail) : null;
  const can = (a: PullRequestAction) => detail?.viewerPermissions.actions.includes(a) === true;
  const primaryAction =
    !detail || detail.state !== "open"
      ? null
      : detail.isDraft && can("ready")
        ? "ready"
        : !can("merge")
          ? null
          : conflicting
            ? "resolve"
            : allowedMergeMethods.length > 0
              ? "merge"
              : null;
  const showsDraftToggle =
    detail?.state === "open" &&
    can(detail.isDraft ? "ready" : "draft") &&
    !(detail.isDraft && primaryAction === "ready");
  const canEnableAutoMerge =
    !autoMergeArmed &&
    !detail?.isDraft &&
    !conflicting &&
    can("enable-auto-merge") &&
    allowedMergeMethods.length > 0;
  const showsAutoMerge =
    detail?.state === "open" &&
    ((autoMergeArmed && can("disable-auto-merge")) || canEnableAutoMerge);
  const showsMergeMethods =
    detail?.state === "open" &&
    can("merge") &&
    !detail.isDraft &&
    !conflicting &&
    allowedMergeMethods.length > 1;
  const toneClass = detail ? pullRequestStateToneClass(detail.state, detail.isDraft) : "";
  const checksSummary = detail ? summarizePullRequestChecks(detail.checks) : null;
  const checksState = detail ? pullRequestChecksState(detail.checks) : null;

  const prNumberLink = (tabIndex?: number) =>
    detail ? (
      <button
        type="button"
        tabIndex={tabIndex}
        onClick={() => openLink(detail.url)}
        className={cn("shrink-0 font-medium underline-offset-2 hover:underline", toneClass)}
        title="Copy link"
        aria-label={`Copy the link to pull request #${detail.number}`}
      >
        #{detail.number}
      </button>
    ) : null;

  const confirmCopy =
    confirmAction === "merge"
      ? [
          "Merge pull request?",
          `This merges #${reference.number} using ${selectedMergeMethod}.`,
          "Merge",
        ]
      : confirmAction === "enable-auto-merge"
        ? [
            "Enable auto-merge?",
            `This merges #${reference.number} using ${selectedMergeMethod} as soon as the host considers it ready, which may be immediately.`,
            "Enable auto-merge",
          ]
        : ["Close pull request?", `This closes #${reference.number} without merging it.`, "Close"];

  const renderFreshness = (iconClassName?: string) =>
    detail && freshness ? (
      <BaseFreshnessWarning
        baseBranch={detail.baseBranch}
        freshness={freshness}
        pending={actionPending}
        onUpdate={(m) => void perform("update-branch", undefined, m)}
        iconClassName={iconClassName}
      />
    ) : null;

  const startFixFinding = (f: PullRequestFinding) =>
    detail && void startHandoff(pullRequestFindingKey(f), buildFixFindingHandoff(detail, f));
  const askAboutSelection = (s: PullRequestAskSelectionInput) =>
    detail &&
    void startHandoff(
      `ask:${s.comment.id}`,
      buildAskAboutLinesHandoff(detail, s.comment, s.question),
      null,
    );

  return (
    <div className="flex h-full min-h-0 w-full flex-col bg-background">
      <div className="grid shrink-0 grid-cols-[minmax(0,1fr)_auto] items-start gap-x-2 border-b border-border/60">
        <div className={cn("ml-4 grid min-w-0 items-center", embedded ? "h-9" : "h-11")}>
          {(
            [
              [
                false,
                detail && (
                  <>
                    <span className="min-w-0 truncate" title={detail.repository}>
                      {detail.repository}
                    </span>
                    {prNumberLink()}
                  </>
                ),
              ],
              [
                true,
                detail && (
                  <>
                    {prNumberLink(condensed ? 0 : -1)}
                    <span
                      className="min-w-0 truncate font-medium text-foreground"
                      title={detail.title}
                    >
                      {detail.title}
                    </span>
                    {conflicting ? (
                      <span
                        className={`${BADGE} h-5 gap-1 rounded bg-error/8 px-1.5 text-[10px] text-destructive dark:bg-error/16`}
                      >
                        <TriangleAlertIcon className="size-3" />
                        Conflicts
                      </span>
                    ) : checksSummary ? (
                      <span className="flex shrink-0 items-center gap-1 text-[10px] text-muted-foreground">
                        {checksState ? (
                          <PullRequestChecksPopover
                            checks={detail.checks}
                            checksState={checksState}
                          />
                        ) : null}
                        {checksSummary}
                      </span>
                    ) : null}
                  </>
                ),
              ],
            ] as const
          ).map(([isCond, content]) => {
            const visible = condensed === isCond;
            return (
              <div
                key={String(isCond)}
                aria-hidden={!visible}
                inert={visible ? undefined : ""}
                className={cn(
                  "col-start-1 row-start-1 flex min-w-0 items-center text-xs transition-opacity motion-reduce:transition-none",
                  isCond ? "gap-1.5" : "gap-1 text-muted-foreground",
                  visible
                    ? "opacity-100 delay-75 duration-150"
                    : "pointer-events-none opacity-0 duration-100",
                )}
              >
                {content}
              </div>
            );
          })}
        </div>

        <div
          className={cn(
            "mr-4 flex min-w-0 flex-nowrap items-center justify-end gap-1",
            embedded ? "h-9" : "h-11",
          )}
        >
          {detail ? (
            <>
              <Menu>
                <MenuTrigger
                  render={
                    <Button
                      aria-label="More pull request actions"
                      className="size-6"
                      size="icon-xs"
                      variant="ghost-muted"
                    >
                      <MoreHorizontalIcon className="size-4" />
                    </Button>
                  }
                />
                <MenuPopup align="end" side="bottom" className="min-w-72">
                  <MenuItem disabled={detailQuery.isPending} onClick={refreshFromHost}>
                    <RefreshCwIcon className="size-3.5" />
                    Refresh
                  </MenuItem>
                  <MenuDescItem
                    icon={<MessageCircleQuestionIcon className="size-3.5" />}
                    title={handoff === "ask" ? "Opening..." : "Ask a question"}
                    description={
                      openedFromChat
                        ? "Adds the pull request to the chat's composer."
                        : "Opens a chat that knows which pull request you mean."
                    }
                    disabled={handoff !== null}
                    onClick={() =>
                      void startHandoff("ask", buildAskAboutPullRequestHandoff(detail), null)
                    }
                  />
                  <MenuDescItem
                    icon={<BookOpenIcon className="size-3.5" />}
                    title={handoff === "explain" ? "Opening..." : "Explain this PR"}
                    description="A walk through the diff and what to read closely."
                    disabled={handoff !== null}
                    onClick={() =>
                      void startHandoff("explain", buildExplainPullRequestHandoff(detail), null)
                    }
                  />
                  <MenuItem
                    disabled={handoff !== null}
                    onClick={() => void startHandoff("findings", buildFixFindingsHandoff(detail))}
                  >
                    <HammerIcon className="size-3.5" />
                    {handoff === "findings" ? "Preparing..." : handoffLabels.fixFindings}
                  </MenuItem>
                  <MenuSeparator />
                  {detail.state === "open" ? (
                    <>
                      {showsDraftToggle ? (
                        <MenuItem
                          disabled={actionPending}
                          onClick={() => void perform(detail.isDraft ? "ready" : "draft")}
                        >
                          {detail.isDraft ? (
                            <GitPullRequestIcon className="size-3.5" />
                          ) : (
                            <GitPullRequestDraftIcon className="size-3.5" />
                          )}
                          {detail.isDraft ? "Ready for review" : "Convert to draft"}
                        </MenuItem>
                      ) : null}
                      {autoMergeArmed && can("disable-auto-merge") ? (
                        <MenuItem
                          disabled={actionPending}
                          onClick={() => void perform("disable-auto-merge")}
                        >
                          <GitMergeIcon className="size-3.5" />
                          Disable auto-merge
                        </MenuItem>
                      ) : canEnableAutoMerge ? (
                        <MenuItem
                          disabled={actionPending}
                          onClick={() => setConfirmAction("enable-auto-merge")}
                        >
                          <GitMergeIcon className="size-3.5" />
                          Enable auto-merge
                        </MenuItem>
                      ) : null}
                      {showsMergeMethods ? (
                        <>
                          {showsDraftToggle ? <MenuSeparator /> : null}
                          {allowedMergeMethods.map((method) => (
                            <MenuItem
                              key={method}
                              disabled={actionPending}
                              className={
                                method === selectedMergeMethod ? "bg-foreground/[0.08]" : undefined
                              }
                              onClick={() => setMergeMethod(method)}
                            >
                              <GitMergeIcon className="size-3.5" />
                              <span className="capitalize">{method}</span>
                            </MenuItem>
                          ))}
                        </>
                      ) : null}
                      {showsDraftToggle || showsAutoMerge || showsMergeMethods ? (
                        <MenuSeparator />
                      ) : null}
                    </>
                  ) : null}
                  <MenuItem onClick={() => openLink(detail.url)}>
                    <LinkIcon className="size-3.5" />
                    Copy link
                  </MenuItem>
                  {conflicting && primaryAction !== "resolve" ? (
                    <MenuItem
                      disabled={handoff !== null}
                      onClick={() =>
                        void startHandoff("conflicts", {
                          prompt: buildResolveConflictsPrompt(detail),
                        })
                      }
                    >
                      <GitMergeIcon className="size-3.5" />
                      {handoff === "conflicts" ? "Preparing..." : handoffLabels.resolveConflicts}
                    </MenuItem>
                  ) : null}
                  {detail.state === "open" && can("close") ? (
                    <>
                      <MenuSeparator />
                      <MenuItem
                        variant="destructive"
                        disabled={actionPending}
                        onClick={() => setConfirmAction("close")}
                      >
                        <GitPullRequestClosedIcon className="size-3.5" />
                        Close pull request
                      </MenuItem>
                    </>
                  ) : detail.state === "closed" && can("reopen") ? (
                    <>
                      <MenuSeparator />
                      <MenuItem disabled={actionPending} onClick={() => void perform("reopen")}>
                        <GitPullRequestIcon className="size-3.5" />
                        Reopen pull request
                      </MenuItem>
                    </>
                  ) : null}
                </MenuPopup>
              </Menu>
              <Menu>
                <MenuTrigger
                  disabled={handoff !== null}
                  render={
                    <Button size="xs" variant="outline">
                      {handoff?.startsWith("checkout") ? (
                        "Checking out..."
                      ) : (
                        <>
                          <GitBranchIcon className="size-3" />
                          Check out
                          <ChevronDownIcon className="size-3 text-muted-foreground" />
                        </>
                      )}
                    </Button>
                  }
                />
                <MenuPopup align="end" side="bottom" className="min-w-72">
                  <MenuDescItem
                    icon={<GitBranchIcon className="size-3.5" />}
                    title="In a separate worktree"
                    description="Its own folder and chat. Nothing you have open moves."
                    onClick={() => void startHandoff("checkout:worktree", null, "worktree")}
                  />
                  <MenuDescItem
                    icon={<FolderGit2Icon className="size-3.5" />}
                    title="In this repository"
                    description="Switches the branch you are working in, like `gh pr checkout`."
                    onClick={() => void startHandoff("checkout:local", null, "local")}
                  />
                </MenuPopup>
              </Menu>
              {autoMergeArmed ? (
                <span
                  className={`${BADGE} h-5 gap-1 rounded bg-info/8 px-1.5 text-[10px] text-info-foreground dark:bg-info/16`}
                  title="The host will merge this on its own once its requirements are met"
                >
                  <GitMergeIcon aria-hidden className="size-3" />
                  Auto-merge
                </span>
              ) : null}
              {primaryAction === "ready" ? (
                <Button size="xs" disabled={actionPending} onClick={() => void perform("ready")}>
                  Ready for review
                </Button>
              ) : primaryAction === "merge" ? (
                <Button
                  size="xs"
                  disabled={actionPending}
                  onClick={() => setConfirmAction("merge")}
                >
                  {pendingAction === "merge" ? "Merging..." : "Merge"}
                </Button>
              ) : null}
            </>
          ) : null}
        </div>

        <CollapseRow open={condensed} innerRef={condensedRowRef}>
          {detail ? (
            <div className="flex min-w-0 items-center gap-1 px-4 pb-2">
              <span
                className="inline-flex min-w-0 shrink items-center gap-1 font-mono text-[11px] text-muted-foreground"
                title={`${detail.baseBranch} ← ${detail.headBranch}`}
              >
                <span className="truncate">{detail.baseBranch}</span>
                {renderFreshness("size-3")}
                <ArrowLeftIcon aria-label="receives changes from" className="size-3 shrink-0" />
                <span className="truncate">{detail.headBranch}</span>
              </span>
              <span className="ml-auto inline-flex shrink-0 items-center gap-2 text-[11px] text-muted-foreground">
                <span className="inline-flex items-center gap-1 tabular-nums">
                  <FileDiffIcon className="size-3" />
                  {detail.changedFiles.toLocaleString()}
                </span>
                <PullRequestDiffStat
                  additions={detail.additions}
                  deletions={detail.deletions}
                  className="shrink-0 font-mono text-[11px]"
                />
              </span>
            </div>
          ) : null}
        </CollapseRow>

        <CollapseRow open={!condensed} innerRef={foldRef}>
          {detail ? (
            <div className="col-span-2 mt-3 min-w-0 px-4 pb-4">
              {titleDraft === null ? (
                <div className="group flex min-w-0 items-start gap-1">
                  <h1 className="min-w-0 flex-1 text-base font-semibold leading-snug">
                    {detail.title}
                  </h1>
                  {canEditPullRequestChangeRequest(detail) ? (
                    <EditButton label="Edit title" onClick={() => setTitleDraft(detail.title)} />
                  ) : null}
                </div>
              ) : (
                <div className="space-y-2">
                  <Input
                    autoFocus
                    size="sm"
                    disabled={titleSaving}
                    value={titleDraft}
                    aria-label="Pull request title"
                    onChange={(e) => setTitleDraft(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") {
                        e.preventDefault();
                        void saveTitle(titleDraft);
                      } else if (e.key === "Escape") {
                        e.preventDefault();
                        setTitleDraft(null);
                      }
                    }}
                  />
                  <div className="flex justify-end gap-2">
                    <Button
                      size="xs"
                      variant="ghost"
                      disabled={titleSaving}
                      onClick={() => setTitleDraft(null)}
                    >
                      Cancel
                    </Button>
                    <Button
                      size="xs"
                      variant="outline"
                      disabled={titleSaving || !titleDraft.trim()}
                      onClick={() => void saveTitle(titleDraft)}
                    >
                      {titleSaving ? "Saving..." : "Save"}
                    </Button>
                  </div>
                </div>
              )}
              <PullRequestMetaLine className="mt-2 text-xs text-muted-foreground">
                <PullRequestActorLabel actor={detail.author} className="font-medium" />
                <span>updated {formatRelativeTimeLabel(detail.updatedAt)}</span>
              </PullRequestMetaLine>
              <div className="mt-4 flex min-w-0 items-center gap-2 text-xs text-muted-foreground">
                <code
                  className="min-w-0 max-w-48 shrink truncate rounded-md bg-muted px-2 py-1 font-mono text-xs text-foreground"
                  title={detail.baseBranch}
                >
                  {detail.baseBranch}
                </code>
                {renderFreshness()}
                <ArrowLeftIcon aria-label="receives changes from" className="size-4 shrink-0" />
                <button
                  type="button"
                  className="grid min-w-0 max-w-64 shrink cursor-pointer rounded-md bg-muted px-2 py-1 font-mono text-xs text-foreground outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring"
                  aria-label={isBranchCopied ? "Branch name copied" : "Copy pull request branch"}
                  title={isBranchCopied ? "Copied" : "Copy pull request branch"}
                  onClick={() => copyBranch(detail.headBranch)}
                >
                  <code
                    className={cn(
                      "col-start-1 row-start-1 min-w-0 truncate transition-opacity duration-150",
                      isBranchCopied ? "opacity-0" : "opacity-100",
                    )}
                    title={detail.headBranch}
                  >
                    {detail.headBranch}
                  </code>
                  <span
                    aria-hidden="true"
                    className={cn(
                      "col-start-1 row-start-1 truncate text-center transition-opacity duration-150",
                      isBranchCopied ? "opacity-100" : "opacity-0",
                    )}
                  >
                    Copied
                  </span>
                </button>
                <span className="ml-auto inline-flex shrink-0 items-center justify-end gap-2">
                  <span className="inline-flex items-center gap-1.5 tabular-nums">
                    <FileDiffIcon className="size-3.5" />
                    {detail.changedFiles.toLocaleString()}{" "}
                    {detail.changedFiles === 1 ? "file" : "files"}
                  </span>
                  <PullRequestDiffStat
                    additions={detail.additions}
                    deletions={detail.deletions}
                    className="shrink-0 font-mono text-xs"
                  />
                </span>
              </div>
            </div>
          ) : null}
          {detail && conflicting ? (
            <div className="col-span-2 flex items-center gap-1 px-4 pb-3">
              <span
                className={`${BADGE} gap-1.5 rounded-md bg-error/8 px-3 py-1.5 text-xs text-destructive dark:bg-error/16`}
              >
                <TriangleAlertIcon className="size-3.5" />
                Merge conflicts
              </span>
              <Button
                size="xs"
                variant="ghost"
                className="ml-auto text-destructive hover:bg-destructive/8 hover:text-destructive"
                disabled={handoff !== null}
                onClick={() =>
                  void startHandoff("conflicts", { prompt: buildResolveConflictsPrompt(detail) })
                }
              >
                {handoff === "conflicts" ? "Preparing..." : handoffLabels.resolve}
                <ArrowUpRightIcon className="size-3.5 text-destructive" />
              </Button>
            </div>
          ) : null}
        </CollapseRow>
      </div>

      <div
        className="relative min-h-0 flex-1 overflow-hidden"
        onScrollCapture={(e) => {
          const scroller = e.target as HTMLElement;
          scrollerRef.current = scroller;
          const top = scroller.scrollTop;
          setCondensed((prev) => {
            const foldHeight = foldRef.current?.scrollHeight ?? 0;
            let next = prev;
            if (prev) {
              if (top < 4 && foldHeight > 0) next = false;
            } else if (foldHeight > 0 && top > foldHeight + 32) {
              compensationRef.current = -(
                foldHeight - (condensedRowRef.current?.scrollHeight ?? 0)
              );
              next = true;
            }
            chromeStateByTab.current[tab] = next;
            return next;
          });
        }}
      >
        {detailQuery.isPending && !detail ? (
          tab === "timeline" ? (
            <Ghost kind="timeline" rows={6} />
          ) : tab === "code" ? (
            <Ghost kind="diff" label="Loading pull request diff..." />
          ) : (
            <Ghost kind="detail" />
          )
        ) : detailQuery.error && !detail ? (
          <UnavailableState
            page
            title="Could not load pull requests"
            error={detailQuery.error}
            onRetry={refreshDetail}
          />
        ) : detail ? (
          <>
            {mountedTabs.has("summary") ? (
              <div className={cn("absolute inset-0", tab !== "summary" && "invisible")}>
                <PullRequestSummaryTab
                  reference={reference}
                  detail={detail}
                  activityPending={activityPending}
                  activityError={activityError}
                  pendingFinding={handoff}
                  fixFindingLabel={handoffLabels.fixFinding}
                  fixCheckLabel={handoffLabels.fixCheck}
                  onFixFinding={startFixFinding}
                  onRefresh={refreshDetail}
                />
              </div>
            ) : null}
            {mountedTabs.has("timeline") ? (
              <div className={cn("absolute inset-0", tab !== "timeline" && "invisible")}>
                {activityPending ? (
                  <Ghost kind="timeline" rows={6} />
                ) : activityError ? (
                  <UnavailableState
                    title="Could not load pull request activity"
                    error={activityError}
                    onRetry={activityQuery.refresh}
                  />
                ) : (
                  <PullRequestTimelineTab
                    detail={detail}
                    reference={reference}
                    order={timelineOrder}
                    onOpenCommit={(oid) => {
                      setSelectedCodeCommitOid(oid);
                      setTab("code");
                    }}
                    onRefresh={refreshDetail}
                  />
                )}
              </div>
            ) : null}
            {mountedTabs.has("code") ? (
              <div className={cn("absolute inset-0", tab !== "code" && "invisible")}>
                <Suspense fallback={<Ghost kind="diff" label="Loading pull request diff..." />}>
                  <PullRequestCodeTab
                    onAskAboutSelection={askAboutSelection}
                    reference={reference}
                    detail={detail}
                    selectedCommitOid={selectedCodeCommitOid}
                    onSelectedCommitChange={setSelectedCodeCommitOid}
                    pendingFinding={handoff}
                    fixFindingLabel={handoffLabels.fixFinding}
                    onFixFinding={startFixFinding}
                    onRefresh={refreshDetail}
                    refreshToken={refreshToken}
                  />
                </Suspense>
              </div>
            ) : null}
          </>
        ) : null}
      </div>

      {detail ? (
        <nav
          className={
            embedded
              ? "flex h-[2.4rem] shrink-0 items-center gap-0.5 border-t border-border/60 bg-background px-3"
              : "mx-3 mt-2 mb-3 flex h-11 shrink-0 items-center gap-0.5 rounded-full border bg-card pr-4 pl-1.5"
          }
          aria-label="Pull request tabs"
        >
          {TABS.map(([value, label]) => (
            <button
              key={value}
              type="button"
              aria-pressed={tab === value}
              onClick={() => setTab(value)}
              className={cn(
                "inline-flex items-center gap-1.5 text-xs transition-colors",
                embedded ? "rounded-md px-2.5 py-1" : "rounded-full px-3 py-1.5",
                tab === value
                  ? "bg-foreground/12 text-foreground"
                  : "text-muted-foreground hover:text-foreground",
              )}
            >
              {label}
            </button>
          ))}
          {tab === "summary" ? (
            <span
              className="ml-auto inline-flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground"
              aria-label={checksSummary ? `Checks: ${checksSummary}` : "Checks"}
            >
              {checksState ? (
                <PullRequestChecksPopover checks={detail.checks} checksState={checksState} />
              ) : (
                <CircleDotIcon aria-hidden className="size-3.5" />
              )}
              {checksSummary}
            </span>
          ) : tab === "timeline" ? (
            <div className="ml-auto flex shrink-0 items-center gap-2 text-xs text-muted-foreground">
              <PullRequestMetaLine
                className={cn(
                  "whitespace-nowrap text-[11px] transition-opacity max-[440px]:hidden",
                  (activityPending || activityError) && "opacity-35",
                )}
              >
                {(
                  [
                    [MessageSquareIcon, detail.commentCount, "comment", "comments", "Comments"],
                    [
                      GitCommitHorizontalIcon,
                      detail.commits.length,
                      "commit",
                      "commits",
                      "Commits",
                    ],
                  ] as const
                ).map(([Icon, count, one, many, label]) => (
                  <span
                    key={label}
                    className="inline-flex items-center gap-1"
                    aria-label={
                      activityError
                        ? `${label} unavailable`
                        : `${count.toLocaleString()} ${count === 1 ? one : many}`
                    }
                  >
                    <Icon aria-hidden className="size-3" />
                    {activityError ? "—" : activityPending ? "…" : count.toLocaleString()}
                  </span>
                ))}
              </PullRequestMetaLine>
              <OrderToggle
                order={timelineOrder}
                noun="activity"
                onToggle={() => setTimelineOrder((v) => (v === "newest" ? "oldest" : "newest"))}
              />
            </div>
          ) : null}
        </nav>
      ) : null}

      <ConfirmDialog
        open={confirmAction !== null}
        title={confirmCopy[0]!}
        description={confirmCopy[1]!}
        confirmLabel={confirmCopy[2]!}
        destructive={confirmAction === "close"}
        pending={actionPending}
        onClose={() => setConfirmAction(null)}
        onConfirm={() => {
          const action = confirmAction;
          setConfirmAction(null);
          if (action === "close") void perform("close");
          else if (action) void perform(action, selectedMergeMethod);
        }}
      />
    </div>
  );
}
