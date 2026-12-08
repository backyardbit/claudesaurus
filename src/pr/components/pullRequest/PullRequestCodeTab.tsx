import type {
  CodeViewItem,
  DiffLineAnnotation,
  FileDiffContentsLoader,
  FileDiffMetadata,
  SelectedLineRange,
} from "@pierre/diffs";
import type { CodeViewDiffItem } from "@pierre/diffs/react";
import {
  ChevronDownIcon,
  ChevronRightIcon,
  ChevronsDownUpIcon,
  ChevronsUpDownIcon,
  Columns2Icon,
  MessageSquareIcon,
  MessageSquareOffIcon,
  Rows3Icon,
  SparklesIcon,
  TextWrapIcon,
  TriangleAlertIcon,
  XIcon,
} from "lucide-react";
import { type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react";
import type {
  PullRequestDetailView,
  PullRequestDiffSide,
  PullRequestOmittedFileStat,
  PullRequestRef,
  PullRequestReviewPosition,
  PullRequestReviewThread,
} from "~/contracts";
import {
  buildFileDiffRenderKey,
  fnv1a32,
  getDiffLineStat,
  getRenderablePatch,
  type RenderablePatch,
  resolveFileDiffPath,
  resolveFileDiffPreviousPath,
  useTheme,
} from "~/lib/diffRendering";
import { callPr, usePrQuery } from "~/lib/prApi";
import {
  buildDiffReviewComment,
  type ReviewCommentContext,
  resolveDiffReviewPosition,
} from "~/reviewCommentContext";
import { StyledDiffCodeView } from "../diffs/StyledDiffCodeView";
import {
  Button,
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
  cn,
  Menu,
  MenuItem,
  MenuPopup,
  MenuTrigger,
  Tip,
  TipButton,
  toastManager,
} from "../ui";
import {
  DiffCommentAnnotation,
  nextPendingReviewCommentId,
  type PendingReviewComment,
  PendingReviewCommentCard,
  PullRequestReviewBar,
  ReviewThreadCard,
} from "./PullRequestReview";
import {
  canEditPullRequestComment,
  type PullRequestFinding,
  pullRequestFindingKey,
} from "./pullRequestDetail.logic";
import { orderDiffFiles } from "./pullRequestFileOrder.logic";
import { Ghost, PullRequestDiffStat, PullRequestMetaLine } from "./pullRequestPresentation";

interface ReviewAnnotationGroup {
  threads: ReadonlyArray<PullRequestReviewThread>;
  pending: ReadonlyArray<PendingReviewComment>;
  draft: boolean;
}
type ReviewAnnotation = DiffLineAnnotation<ReviewAnnotationGroup>;

interface DiffSlice {
  cursor: string | null;
  patch: string;
  truncated: boolean;
  nextCursor: string | null;
  omittedFileStats: ReadonlyArray<PullRequestOmittedFileStat>;
}

interface DraftAnchor {
  fileKey: string;
  path: string;
  oldPath: string | null;
  position: PullRequestReviewPosition;
  range: SelectedLineRange;
}

export interface PullRequestAskSelectionInput {
  comment: ReviewCommentContext;
  question: string;
}

const COMMIT_PAGE_SIZE = 10;
const NO_SLICES: ReadonlyArray<DiffSlice> = [];

const isLineInFileDiff = (file: FileDiffMetadata, side: PullRequestDiffSide, line: number) =>
  file.hunks.some((h) =>
    side === "left"
      ? line >= h.deletionStart && line < h.deletionStart + h.deletionCount
      : line >= h.additionStart && line < h.additionStart + h.additionCount,
  );

const anchorOf = (p: PullRequestReviewPosition): { line: number; side: PullRequestDiffSide } =>
  p.kind === "added"
    ? { line: p.newLine, side: "right" }
    : p.kind === "deleted"
      ? { line: p.oldLine, side: "left" }
      : { line: p.side === "left" ? p.oldLine : p.newLine, side: p.side };

const RawSlicesView = ({
  slices,
  bordered = false,
}: {
  slices: ReadonlyArray<Extract<RenderablePatch, { kind: "raw" }>>;
  bordered?: boolean;
}) => (
  <div className={cn("space-y-4 px-4 py-5", bordered && "border-t border-border/60")}>
    {slices.map((s) => (
      <div key={`${s.reason}:${s.text.slice(0, 64)}`} className="space-y-2">
        <p className="text-xs text-muted-foreground">{s.reason}</p>
        <pre className="whitespace-pre-wrap break-words font-mono text-xs">{s.text}</pre>
      </div>
    ))}
  </div>
);

export function PullRequestCodeTab({
  reference,
  detail,
  selectedCommitOid: commit,
  onSelectedCommitChange,
  pendingFinding,
  fixFindingLabel,
  onFixFinding,
  onAskAboutSelection,
  onRefresh,
  refreshToken,
}: {
  reference: PullRequestRef;
  detail: PullRequestDetailView;
  selectedCommitOid: string | null;
  onSelectedCommitChange: (oid: string | null) => void;
  pendingFinding: string | null;
  fixFindingLabel: string;
  onFixFinding: (finding: PullRequestFinding) => void;
  onAskAboutSelection: (input: PullRequestAskSelectionInput) => void;
  onRefresh: () => void;
  refreshToken: number;
}) {
  const { resolvedTheme, syntaxThemeName } = useTheme();
  const [toggledFiles, setToggledFiles] = useState<ReadonlySet<string>>(() => new Set());
  const [visibleCommitCount, setVisibleCommitCount] = useState(COMMIT_PAGE_SIZE);
  const [foldOverride, setFoldOverride] = useState<"expanded" | "folded" | null>(null);
  const [diffRenderMode, setDiffRenderMode] = useState<"stacked" | "split">("stacked");
  const [wordWrap, setWordWrap] = useState(false);
  const [selectedLines, setSelectedLines] = useState<{
    id: string;
    range: SelectedLineRange;
  } | null>(null);
  const [draft, setDraft] = useState<DraftAnchor | null>(null);
  const [pendingComments, setPendingComments] = useState<ReadonlyArray<PendingReviewComment>>([]);
  const [reviewSummary, setReviewSummary] = useState("");
  const [threadPending, setThreadPending] = useState(false);
  const [orphansOpen, setOrphansOpen] = useState(false);
  const [reviewOpen, setReviewOpen] = useState(false);
  const [sliceState, setSliceState] = useState<{
    key: string;
    cursor: string | null;
    slices: ReadonlyArray<DiffSlice>;
  }>({ key: "", cursor: null, slices: NO_SLICES });
  const parseCache = useRef(new Map<string, RenderablePatch>());

  const referenceKey = `${reference.repository}#${reference.number}`;
  const scopeKey = commit === null ? referenceKey : `${referenceKey}@${commit}`;
  useEffect(() => {
    setDraft(null);
    setSelectedLines(null);
    setToggledFiles(new Set());
    setFoldOverride(null);
    setVisibleCommitCount(COMMIT_PAGE_SIZE);
    setOrphansOpen(false);
    setSliceState({ key: scopeKey, cursor: null, slices: NO_SLICES });
    parseCache.current.clear();
  }, [scopeKey]);

  const loadedSlices = sliceState.key === scopeKey ? sliceState.slices : NO_SLICES;
  const cursor = sliceState.key === scopeKey ? sliceState.cursor : null;
  const diffQuery = usePrQuery("diff", {
    ...reference,
    ...(cursor === null ? {} : { cursor }),
    ...(commit === null ? {} : { commit }),
  });

  useEffect(() => {
    const data = diffQuery.data;
    if (!data) return;
    setSliceState((prev) => {
      const slices = prev.key === scopeKey ? prev.slices : NO_SLICES;
      const next: DiffSlice = {
        cursor,
        patch: data.patch,
        truncated: data.truncated,
        nextCursor: data.nextCursor,
        omittedFileStats: data.omittedFileStats ?? [],
      };
      const index = slices.findIndex((s) => s.cursor === cursor);
      if (index === -1) return { key: scopeKey, cursor, slices: [...slices, next] };
      if (JSON.stringify(slices[index]) === JSON.stringify(next)) return prev;
      return { key: scopeKey, cursor, slices: [...slices.slice(0, index), next] };
    });
  }, [cursor, diffQuery.data, scopeKey]);

  const appliedRefreshToken = useRef(refreshToken);
  useEffect(() => {
    if (appliedRefreshToken.current === refreshToken) return;
    appliedRefreshToken.current = refreshToken;
    setSliceState({ key: scopeKey, cursor: null, slices: NO_SLICES });
  }, [refreshToken, scopeKey]);

  const loadDiffFiles = useMemo<FileDiffContentsLoader>(
    () => async (fileDiff) => {
      const newPath = resolveFileDiffPath(fileDiff);
      const oldPath = fileDiff.prevName
        ? resolveFileDiffPath({ ...fileDiff, name: fileDiff.prevName })
        : newPath;
      const res = await callPr("diffFileContents", {
        ...reference,
        ...(commit === null ? {} : { commit }),
        changeType: fileDiff.type,
        oldPath,
        newPath,
      });
      if (res._tag !== "Success") throw new Error(res.error);
      const key = `pull-request:${referenceKey}:${detail.updatedAt}:${commit ?? "all"}`;
      const newFile = {
        name: newPath,
        contents: res.value.newContents,
        cacheKey: `${key}:new:${newPath}`,
      };
      return fileDiff.type === "rename-pure"
        ? { oldFile: null, newFile }
        : {
            oldFile: {
              name: oldPath,
              contents: res.value.oldContents,
              cacheKey: `${key}:old:${oldPath}`,
            },
            newFile,
          };
    },
    [commit, detail.updatedAt, reference, referenceKey],
  );

  const { comment: canComment, resolve: canResolve, verdicts } = detail.viewerPermissions;
  const canCommentOnLines = canComment && commit === null;

  const parsedSlices = useMemo(
    () =>
      loadedSlices.map((slice) => {
        const key = `pull-request:${scopeKey}:${slice.cursor ?? "first"}:${fnv1a32(slice.patch)}`;
        const cached = parseCache.current.get(key);
        if (cached) return cached;
        const parsed = getRenderablePatch(slice.patch, key, { compactPartialHunkOffsets: true });
        if (parsed) parseCache.current.set(key, parsed);
        return parsed;
      }),
    [loadedSlices, scopeKey],
  );
  const files = useMemo(
    () => parsedSlices.flatMap((p) => (p?.kind === "files" ? orderDiffFiles(p.files) : [])),
    [parsedSlices],
  );
  const nextCursor = loadedSlices.at(-1)?.nextCursor ?? null;
  const withheldContent =
    loadedSlices.some((s) => s.truncated) || parsedSlices.some((p) => p?.kind === "raw");

  const placedThreadIds = useMemo(() => {
    const placed = new Set<string>();
    if (commit !== null) return placed;
    for (const file of files) {
      const path = resolveFileDiffPath(file);
      for (const t of detail.reviewThreads) {
        if (t.path === path && t.line !== null && isLineInFileDiff(file, t.side, t.line))
          placed.add(t.id);
      }
    }
    return placed;
  }, [commit, detail.reviewThreads, files]);

  const items = useMemo<CodeViewDiffItem<ReviewAnnotationGroup>[]>(
    () =>
      files.map((fileDiff) => {
        const fileKey = buildFileDiffRenderKey(fileDiff);
        const path = resolveFileDiffPath(fileDiff);
        const groups = new Map<
          string,
          {
            side: PullRequestDiffSide;
            line: number;
            threads: PullRequestReviewThread[];
            pending: PendingReviewComment[];
            draft: boolean;
          }
        >();
        const groupAt = (side: PullRequestDiffSide, line: number) => {
          const key = `${side}:${line}`;
          let g = groups.get(key);
          if (!g) {
            g = { side, line, threads: [], pending: [], draft: false };
            groups.set(key, g);
          }
          return g;
        };
        for (const t of detail.reviewThreads) {
          if (t.path === path && t.line !== null && placedThreadIds.has(t.id))
            groupAt(t.side, t.line).threads.push(t);
        }
        if (commit === null) {
          for (const c of pendingComments) {
            if (c.path !== path) continue;
            const a = anchorOf(c.position);
            groupAt(a.side, a.line).pending.push(c);
          }
        }
        if (draft?.fileKey === fileKey) {
          const a = anchorOf(draft.position);
          groupAt(a.side, a.line).draft = true;
        }
        const foldedByDefault = foldOverride !== "expanded";
        const collapsed = toggledFiles.has(fileKey) ? !foldedByDefault : foldedByDefault;
        const annotations: ReviewAnnotation[] = [...groups.values()].map((g) => ({
          side: g.side === "left" ? "deletions" : "additions",
          lineNumber: g.line,
          metadata: { threads: g.threads, pending: g.pending, draft: g.draft },
        }));
        return {
          id: fileKey,
          type: "diff" as const,
          fileDiff,
          annotations,
          collapsed,
          version: fnv1a32(
            `${syntaxThemeName}:${collapsed ? 1 : 0}:${JSON.stringify(annotations)}`,
          ),
        };
      }),
    [
      commit,
      detail.reviewThreads,
      draft,
      files,
      foldOverride,
      pendingComments,
      placedThreadIds,
      syntaxThemeName,
      toggledFiles,
    ],
  );

  const lineStat = useMemo(() => getDiffLineStat(files), [files]);
  const omittedFileStats = useMemo(
    () => new Map(loadedSlices.flatMap((s) => s.omittedFileStats.map((f) => [f.path, f] as const))),
    [loadedSlices],
  );
  const allFilesCollapsed = items.length > 0 && items.every((item) => item.collapsed === true);

  const [sentinel, setSentinel] = useState<HTMLDivElement | null>(null);
  useEffect(() => {
    if (!sentinel || !nextCursor || nextCursor === cursor || diffQuery.isPending || diffQuery.error)
      return;
    const observer = new IntersectionObserver(
      (observed) => {
        if (observed.some((e) => e.isIntersecting))
          setSliceState((p) => ({ ...p, cursor: nextCursor }));
      },
      { rootMargin: "240px" },
    );
    observer.observe(sentinel);
    return () => observer.disconnect();
  }, [cursor, diffQuery.error, diffQuery.isPending, nextCursor, sentinel]);

  const toggleFile = useCallback(
    (fileKey: string) =>
      setToggledFiles((cur) => {
        const next = new Set(cur);
        if (next.has(fileKey)) next.delete(fileKey);
        else next.add(fileKey);
        return next;
      }),
    [],
  );

  const orderedCommits = useMemo(
    () =>
      detail.commits.toSorted((a, b) => Date.parse(b.committedDate) - Date.parse(a.committedDate)),
    [detail.commits],
  );
  const selectedCommit = orderedCommits.find((e) => e.oid === commit);
  useEffect(() => {
    if (commit !== null && !selectedCommit) onSelectedCommitChange(null);
  }, [commit, onSelectedCommitChange, selectedCommit]);

  const beginComment = useCallback(
    (range: SelectedLineRange | null, context: { item: CodeViewItem<ReviewAnnotationGroup> }) => {
      if (!range || !canCommentOnLines || context.item.type !== "diff") return;
      const file = files.find((f) => buildFileDiffRenderKey(f) === context.item.id);
      if (!file) return;
      const path = resolveFileDiffPath(file);
      const prevPath = resolveFileDiffPreviousPath(file);
      const position = resolveDiffReviewPosition(file, range.end, range.endSide ?? range.side);
      if (position)
        setDraft({
          fileKey: context.item.id,
          path,
          oldPath: prevPath === path ? null : prevPath,
          position,
          range,
        });
    },
    [canCommentOnLines, files],
  );

  const askAboutSelection = (anchor: DraftAnchor, question: string) => {
    const file = files.find((f) => buildFileDiffRenderKey(f) === anchor.fileKey);
    const comment = file
      ? buildDiffReviewComment({
          id: `pull-request-selection:${anchor.fileKey}:${anchor.range.start}:${anchor.range.end}`,
          fileDiff: file,
          range: anchor.range,
          text: question,
        })
      : null;
    setDraft(null);
    setSelectedLines(null);
    if (comment) onAskAboutSelection({ comment, question });
  };

  const renderCodeViewFooter = () =>
    nextCursor === null ? null : (
      <div
        ref={setSentinel}
        className="flex items-center justify-center gap-2 py-2 text-xs text-muted-foreground"
      >
        {diffQuery.error ? (
          <>
            <span>The rest of this diff could not be loaded.</span>
            <Button size="xs" variant="outline" onClick={() => diffQuery.refresh()}>
              Retry
            </Button>
          </>
        ) : diffQuery.isPending ? (
          "Loading more files..."
        ) : null}
      </div>
    );

  const renderHeaderPrefix = (item: CodeViewItem<ReviewAnnotationGroup>) => {
    const collapsed = item.collapsed === true;
    return (
      <Button
        size="icon-micro"
        variant="ghost-muted"
        aria-expanded={!collapsed}
        aria-label={collapsed ? "Expand diff" : "Collapse diff"}
        className="mr-1 rounded hover:bg-transparent"
        onClick={(e) => {
          e.stopPropagation();
          toggleFile(item.id);
        }}
      >
        {collapsed ? (
          <ChevronRightIcon className="size-4" />
        ) : (
          <ChevronDownIcon className="size-4" />
        )}
      </Button>
    );
  };

  const renderHeaderMetadata = (item: CodeViewItem<ReviewAnnotationGroup>) => {
    if (item.type !== "diff") return null;
    let { additions, deletions } = getDiffLineStat([item.fileDiff]);
    if (additions === 0 && deletions === 0) {
      const w = omittedFileStats.get(resolveFileDiffPath(item.fileDiff));
      if (w) ({ additions, deletions } = w);
    }
    return (
      <PullRequestDiffStat
        additions={additions}
        deletions={deletions}
        className="font-mono text-[11px]"
      />
    );
  };

  const diffViewOptions = useMemo(
    () => ({
      diffStyle: diffRenderMode === "split" ? ("split" as const) : ("unified" as const),
      lineDiffType: "none" as const,
      overflow: wordWrap ? ("wrap" as const) : ("scroll" as const),
      theme: syntaxThemeName,
      themeType: resolvedTheme,
      stickyHeaders: true,
      loadDiffFiles,
      enableGutterUtility: canCommentOnLines && draft === null,
      enableLineSelection: canCommentOnLines && draft === null,
      onGutterUtilityClick: beginComment,
      onLineSelectionEnd: beginComment,
    }),
    [
      diffRenderMode,
      wordWrap,
      resolvedTheme,
      syntaxThemeName,
      loadDiffFiles,
      canCommentOnLines,
      draft,
      beginComment,
    ],
  );

  const runThreadCommand = async (label: string, run: () => Promise<{ readonly _tag: string }>) => {
    if (threadPending) return false;
    setThreadPending(true);
    const res = await run();
    setThreadPending(false);
    if (res._tag === "Failure") {
      toastManager.add({ type: "error", title: label });
      return false;
    }
    onRefresh();
    return true;
  };

  const renderThreadCard = (thread: PullRequestReviewThread) => (
    <ReviewThreadCard
      key={thread.id}
      thread={thread}
      canResolve={canResolve}
      reference={reference}
      pending={threadPending}
      fixPending={pendingFinding === pullRequestFindingKey({ kind: "thread", thread })}
      fixLabel={fixFindingLabel}
      onFix={() => onFixFinding({ kind: "thread", thread })}
      onReply={(body) =>
        runThreadCommand("Reply could not be posted", () =>
          callPr("replyToThread", { ...reference, threadId: thread.id, body }),
        )
      }
      canEditComment={(c) =>
        canEditPullRequestComment(detail, { author: c.author, kind: "review-comment" })
      }
      onEditComment={(commentId, body) =>
        runThreadCommand("The comment could not be saved", () =>
          callPr("updateComment", { ...reference, commentId, kind: "review-comment", body }),
        )
      }
      onToggleResolved={() =>
        void runThreadCommand("The conversation could not be updated", () =>
          callPr("setThreadResolution", {
            ...reference,
            threadId: thread.id,
            resolved: !thread.isResolved,
          }),
        )
      }
      onReacted={onRefresh}
    />
  );

  const renderAnnotation = (annotation: ReviewAnnotation) => (
    <div className="py-1 font-sans text-foreground">
      {annotation.metadata.threads.map(renderThreadCard)}
      {annotation.metadata.pending.map((c) => (
        <PendingReviewCommentCard
          key={c.id}
          comment={c}
          onRemove={() => setPendingComments((cur) => cur.filter((x) => x.id !== c.id))}
        />
      ))}
      {annotation.metadata.draft && draft ? (
        <DiffCommentAnnotation
          rangeLabel={`${draft.path}:${anchorOf(draft.position).line}`}
          submitLabel="Add to review"
          secondaryAction={{
            label: "Ask",
            icon: <SparklesIcon className="size-3" />,
            allowEmpty: true,
            onAction: (q) => askAboutSelection(draft, q),
          }}
          onCancel={() => {
            setDraft(null);
            setSelectedLines(null);
          }}
          onComment={(body) => {
            setPendingComments((cur) => [
              ...cur,
              {
                id: nextPendingReviewCommentId(),
                path: draft.path,
                ...(draft.oldPath === null ? {} : { oldPath: draft.oldPath }),
                position: draft.position,
                body,
              },
            ]);
            setDraft(null);
            setSelectedLines(null);
          }}
        />
      ) : null}
    </div>
  );

  const reviewOverlay =
    verdicts.length === 0 ? null : (
      <div className="pointer-events-none absolute inset-x-0 bottom-0 z-10">
        {reviewOpen ? (
          <div className="floating pointer-events-auto absolute inset-x-3 bottom-3 rounded-2xl shadow-lg">
            <Button
              size="icon-sm"
              variant="ghost"
              aria-label="Close review"
              className="absolute top-2 right-2"
              onClick={() => setReviewOpen(false)}
            >
              <XIcon className="size-3.5" />
            </Button>
            <PullRequestReviewBar
              reference={reference}
              verdicts={verdicts}
              comments={pendingComments}
              summary={reviewSummary}
              onSummaryChange={setReviewSummary}
              onClearComments={() => setPendingComments([])}
              onSubmitted={(ids, body) => {
                const removed = new Set(ids);
                setPendingComments((cur) => cur.filter((c) => !removed.has(c.id)));
                setReviewSummary((cur) => (cur === body ? "" : cur));
                onRefresh();
                setReviewOpen(false);
              }}
            />
          </div>
        ) : (
          <Button
            className="pointer-events-auto absolute right-4 bottom-3 rounded-full shadow-lg"
            onClick={() => setReviewOpen(true)}
            size="compact"
            variant="floating"
          >
            <MessageSquareIcon className="size-3.5" />
            Review
            {pendingComments.length > 0 ? (
              <span className="flex size-4 items-center justify-center rounded-full bg-accent text-[10px] tabular-nums text-accent-foreground">
                {pendingComments.length}
              </span>
            ) : null}
          </Button>
        )}
      </div>
    );

  const scopeLabel = selectedCommit ? selectedCommit.messageHeadline : "All commits";
  const toolbar = (
    <div className="flex h-10 min-h-10 shrink-0 items-center justify-between gap-2 border-b border-border/60 bg-background px-4 text-xs text-muted-foreground">
      <div className="flex min-w-0 flex-1 items-center gap-3">
        {orderedCommits.length > 0 ? (
          <Menu>
            <MenuTrigger
              className="inline-flex h-6 max-w-64 items-center gap-1 rounded-md bg-accent px-2 text-xs font-medium text-accent-foreground outline-none hover:bg-accent/80 focus-visible:ring-2 focus-visible:ring-ring"
              aria-label={`Diff scope: ${scopeLabel}`}
            >
              <span className="truncate">{scopeLabel}</span>
              <ChevronDownIcon className="size-3.5 shrink-0 opacity-70" />
            </MenuTrigger>
            <MenuPopup align="start" className="w-80">
              <MenuItem
                className={commit === null ? "bg-foreground/[0.08]" : undefined}
                onClick={() => onSelectedCommitChange(null)}
              >
                <span>All commits</span>
              </MenuItem>
              {orderedCommits.slice(0, visibleCommitCount).map((e) => (
                <MenuItem
                  key={e.oid}
                  className={e.oid === commit ? "bg-foreground/[0.08]" : undefined}
                  onClick={() => onSelectedCommitChange(e.oid)}
                >
                  <span className="min-w-0 truncate" title={e.messageHeadline}>
                    {e.messageHeadline}
                  </span>
                  <span className="ml-auto shrink-0 font-mono text-xs text-muted-foreground">
                    {e.oid.slice(0, 7)}
                  </span>
                </MenuItem>
              ))}
              {orderedCommits.length > visibleCommitCount ? (
                <MenuItem
                  closeOnClick={false}
                  onClick={() => setVisibleCommitCount((n) => n + COMMIT_PAGE_SIZE)}
                >
                  <span className="text-muted-foreground">
                    Show more ({orderedCommits.length - visibleCommitCount} left)
                  </span>
                </MenuItem>
              ) : null}
            </MenuPopup>
          </Menu>
        ) : null}
        <PullRequestMetaLine>
          <span className="shrink-0 tabular-nums">
            {files.length} {files.length === 1 ? "file" : "files"}
            {nextCursor === null ? "" : "+"}
          </span>
          {withheldContent ? (
            <Tip
              side="bottom"
              label="The host withheld part of this diff — a binary file, or a change too large to inline."
            >
              <span className="flex shrink-0 items-center">
                <TriangleAlertIcon
                  aria-label="Some of this diff was not shown"
                  className="size-3.5 text-amber-600 dark:text-amber-500"
                />
              </span>
            </Tip>
          ) : null}
          {commit !== null && canComment ? (
            <Tip
              side="bottom"
              label="A comment is anchored to the whole change, so switch to All commits to write one."
            >
              <span className="flex shrink-0 items-center">
                <MessageSquareOffIcon
                  aria-label="Line comments are written from the whole change"
                  className="size-3.5"
                />
              </span>
            </Tip>
          ) : null}
        </PullRequestMetaLine>
      </div>
      <div className="flex shrink-0 items-center gap-1">
        <PullRequestDiffStat
          additions={lineStat.additions}
          deletions={lineStat.deletions}
          className="mr-1"
        />
        {items.length > 0 ? (
          <TipButton
            label={allFilesCollapsed ? "Expand all files" : "Collapse all files"}
            size="icon-sm"
            variant="ghost"
            onClick={() => {
              setFoldOverride(allFilesCollapsed ? "expanded" : "folded");
              setToggledFiles(new Set());
            }}
          >
            {allFilesCollapsed ? (
              <ChevronsUpDownIcon className="size-3.5" />
            ) : (
              <ChevronsDownUpIcon className="size-3.5" />
            )}
          </TipButton>
        ) : null}
        {(
          [
            ["stacked", "Stacked diff view", Rows3Icon],
            ["split", "Split diff view", Columns2Icon],
          ] as const
        ).map(([mode, label, Icon]) => (
          <Button
            key={mode}
            size="icon-sm"
            variant="ghost"
            aria-label={label}
            aria-pressed={diffRenderMode === mode}
            className={diffRenderMode === mode ? "bg-accent text-accent-foreground" : undefined}
            onClick={() => setDiffRenderMode(mode)}
          >
            <Icon className="size-3.5" />
          </Button>
        ))}
        <TipButton
          label={wordWrap ? "Disable line wrapping" : "Enable line wrapping"}
          size="icon-sm"
          variant="ghost"
          aria-pressed={wordWrap}
          className={wordWrap ? "bg-accent text-accent-foreground" : undefined}
          onClick={() => setWordWrap((v) => !v)}
        >
          <TextWrapIcon className="size-3.5" />
        </TipButton>
      </div>
    </div>
  );

  const withReviewBar = (body: ReactNode) => (
    <div className="flex h-full min-h-0 flex-col">
      {toolbar}
      <div className="relative min-h-0 flex-1">
        <div className="h-full overflow-auto">{body}</div>
        {reviewOverlay}
      </div>
    </div>
  );

  if (diffQuery.isPending && loadedSlices.length === 0)
    return withReviewBar(<Ghost kind="diff" label="Loading pull request diff..." />);
  if (diffQuery.error && loadedSlices.length === 0)
    return withReviewBar(
      <p className="px-4 py-5 text-sm text-muted-foreground">{diffQuery.error}</p>,
    );

  const rawSlices =
    nextCursor === null ? parsedSlices.flatMap((p) => (p?.kind === "raw" ? [p] : [])) : [];
  if (files.length === 0 && rawSlices.length > 0)
    return withReviewBar(<RawSlicesView slices={rawSlices} />);
  if (items.length === 0 && nextCursor === null) {
    return withReviewBar(
      <p className="px-4 py-5 text-sm text-muted-foreground">
        {commit === null
          ? "This pull request has no file changes."
          : "This commit has no file changes."}
      </p>,
    );
  }

  const orphanThreads = detail.reviewThreads.filter((t) => !placedThreadIds.has(t.id));
  const orphanFiles = new Map<string, PullRequestReviewThread[]>();
  for (const t of orphanThreads) orphanFiles.set(t.path, [...(orphanFiles.get(t.path) ?? []), t]);

  return (
    <div className="flex h-full min-h-0 flex-col">
      {toolbar}
      {orphanFiles.size > 0 ? (
        <Collapsible
          className="shrink-0 border-b border-border/60"
          open={orphansOpen}
          onOpenChange={setOrphansOpen}
        >
          <h2>
            <CollapsibleTrigger className="flex w-full items-center gap-1.5 px-4 py-2 text-left text-xs text-muted-foreground">
              <span>
                {nextCursor === null
                  ? "Conversations not on the current diff"
                  : "Conversations not on the diff loaded so far"}
              </span>
              <ChevronRightIcon
                aria-hidden
                className={cn("size-3.5 transition-transform", orphansOpen && "rotate-90")}
              />
              <span aria-hidden className="tabular-nums">
                {orphanThreads.length}
              </span>
              <span className="sr-only">
                {orphanThreads.length === 1
                  ? "1 conversation"
                  : `${orphanThreads.length} conversations`}
              </span>
            </CollapsibleTrigger>
          </h2>
          <CollapsiblePanel>
            <div className="max-h-64 space-y-3 overflow-auto px-4 pb-3">
              {[...orphanFiles].map(([path, threads]) => (
                <div key={path}>
                  <p className="truncate px-3 text-xs text-muted-foreground" title={path}>
                    {path}
                  </p>
                  <div className="mt-1 space-y-2">
                    {threads.map((t) => (
                      <div key={t.id}>
                        {t.line === null ? null : (
                          <p className="px-3 text-xs text-muted-foreground">Line {t.line}</p>
                        )}
                        {renderThreadCard(t)}
                      </div>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          </CollapsiblePanel>
        </Collapsible>
      ) : null}
      <div
        className="relative min-h-0 flex-1"
        onClickCapture={(e) => {
          for (const node of e.nativeEvent.composedPath?.() ?? []) {
            if (!(node instanceof HTMLElement)) continue;
            if (node instanceof HTMLButtonElement || node instanceof HTMLAnchorElement) return;
            if (node.hasAttribute("data-diffs-header")) {
              const filePath = node.querySelector("[data-title]")?.textContent?.trim();
              const item = filePath
                ? items.find((c) => resolveFileDiffPath(c.fileDiff) === filePath)
                : undefined;
              if (item) toggleFile(item.id);
              return;
            }
          }
        }}
      >
        <StyledDiffCodeView<ReviewAnnotationGroup>
          className="h-full overflow-auto [scrollbar-gutter:stable]"
          items={items}
          selectedLines={selectedLines}
          onSelectedLinesChange={setSelectedLines}
          options={diffViewOptions}
          renderCodeViewFooter={renderCodeViewFooter}
          renderHeaderPrefix={renderHeaderPrefix}
          renderHeaderMetadata={renderHeaderMetadata}
          renderAnnotation={renderAnnotation}
        />
        {reviewOverlay}
      </div>
      {rawSlices.length > 0 ? <RawSlicesView slices={rawSlices} bordered /> : null}
    </div>
  );
}

export default PullRequestCodeTab;
