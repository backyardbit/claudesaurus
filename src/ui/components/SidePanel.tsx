import {
  ArrowUpRight,
  Check,
  CornerDownRight,
  GitBranch,
  GitMerge,
  GitPullRequest,
  GitPullRequestClosed,
  GitPullRequestDraft,
  PanelRightClose,
  PanelRightOpen,
  SquareTerminal,
  X,
} from "lucide-react";
import {
  type CSSProperties,
  memo,
  type PointerEvent,
  type KeyboardEvent as ReactKeyboardEvent,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import type {
  PrBridge,
  PrContext,
  PrHandoffResult,
  PullRequestApi,
  PullRequestMethod,
  PullRequestRef,
} from "../../shared/pr";
import {
  PR_FRAME_EVENT,
  PR_FRAME_REPLY,
  PR_THEME_EVENT,
  PrFrameRequestSchema,
  type PrTabState,
} from "../../shared/prFrame";
import type { BackgroundCommand, SubagentInfo, SubagentStatus } from "../../shared/protocol";
import { isLive } from "../../shared/subagents";
import { formatCompactDuration } from "../format";
import { prKey, rootOf, type SidePanelTab, useActions, useAppState } from "../store";
import { deriveSwarms, isLiveMember, type Swarm } from "../swarms";
import {
  currentTerminalTheme,
  encodeThemeParam,
  onTerminalTheme,
  type TerminalTheme,
} from "../theme";
import { AgentMark } from "./Subagents";
import { SwarmsView } from "./Swarms";

declare global {
  interface Window {
    claudesaurusPr?: PrBridge;
  }
}

type PanelStyle = CSSProperties & Record<"--panel-width", string>;
export type ToggleMode = "urgent" | "active" | "idle";

const ACTIVITY_DEFAULT_WIDTH = 288;
const ACTIVITY_MIN_WIDTH = 220;
const ACTIVITY_MAX_WIDTH = 480;
const PR_MIN_WIDTH = 360;
const CHAT_MIN_WIDTH = 280;
const PR_OVERLAY_MAX_WIDTH = 720;
const ACTIVITY_OVERLAY_MAX_WIDTH = 560;
const SWARMS_DEFAULT_WIDTH = 400;
const SWARMS_MIN_WIDTH = 320;
const SWARMS_MAX_WIDTH = 720;

const STORAGE_ACTIVITY_WIDTH = "claudesaurus:side-panel:activity-width";
const STORAGE_PR_WIDTH = "claudesaurus:side-panel:pr-width";
const STORAGE_SWARMS_WIDTH = "claudesaurus:side-panel:swarms-width";

const IS_MAC = /mac/i.test(globalThis.navigator?.platform ?? "");
const SHORTCUT_LABEL = IS_MAC ? "⌘." : "Ctrl+.";

function defaultPrWidth() {
  return Math.max(PR_MIN_WIDTH, Math.min(760, Math.round(window.innerWidth * 0.52)));
}

const TAB_ORDER: SidePanelTab[] = ["activity", "swarms", "pr"];
const MIN_WIDTHS = {
  activity: ACTIVITY_MIN_WIDTH,
  swarms: SWARMS_MIN_WIDTH,
  pr: PR_MIN_WIDTH,
} satisfies Record<SidePanelTab, number>;
const DEFAULT_WIDTHS = {
  activity: () => ACTIVITY_DEFAULT_WIDTH,
  swarms: () => SWARMS_DEFAULT_WIDTH,
  pr: defaultPrWidth,
} satisfies Record<SidePanelTab, () => number>;
const STORAGE_WIDTHS = {
  activity: STORAGE_ACTIVITY_WIDTH,
  swarms: STORAGE_SWARMS_WIDTH,
  pr: STORAGE_PR_WIDTH,
} satisfies Record<SidePanelTab, string>;

function clampWidth(tab: SidePanelTab, width: number) {
  if (tab === "activity") {
    return Math.max(ACTIVITY_MIN_WIDTH, Math.min(ACTIVITY_MAX_WIDTH, width));
  }
  if (tab === "swarms") {
    const viewportMax = Math.max(SWARMS_MIN_WIDTH, window.innerWidth - CHAT_MIN_WIDTH);
    return Math.max(SWARMS_MIN_WIDTH, Math.min(SWARMS_MAX_WIDTH, viewportMax, width));
  }
  const viewportMax = Math.max(PR_MIN_WIDTH, window.innerWidth - CHAT_MIN_WIDTH);
  return Math.max(PR_MIN_WIDTH, Math.min(viewportMax, width));
}

function readStoredWidth(key: string, fallback: number): number {
  try {
    const raw = window.localStorage.getItem(key);
    const parsed = raw ? Number(raw) : Number.NaN;
    return Number.isFinite(parsed) && parsed > 0 ? parsed : fallback;
  } catch {
    return fallback;
  }
}

function writeStoredWidth(key: string, value: number) {
  try {
    window.localStorage.setItem(key, String(Math.round(value)));
  } catch {
    return;
  }
}

function isNarrowOverlay(tab: SidePanelTab) {
  return tab === "pr"
    ? window.innerWidth <= PR_OVERLAY_MAX_WIDTH
    : window.innerWidth <= ACTIVITY_OVERLAY_MAX_WIDTH;
}

function useNow(active: boolean) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active) return;
    setNow(Date.now());
    const id = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(id);
  }, [active]);
  return now;
}

export function deriveSidePanel(
  subagents: SubagentInfo[],
  background: BackgroundCommand[],
  openPrs: PullRequestRef[],
  tab: SidePanelTab,
  swarms: Swarm[],
) {
  const urgentSubagents = subagents.filter((s) => s.status === "blocked" || s.status === "asking");
  const runningSubagents = subagents.filter(
    (s) => s.status === "starting" || s.status === "working",
  );
  const finishedSubagents = subagents.filter((s) => !isLive(s));
  const liveBackground = background.filter((c) => c.endedAt === null);
  const liveRuns = swarms.filter((s) => s.source !== "subagents" && isLiveMember(s));
  const activeCount =
    urgentSubagents.length + runningSubagents.length + liveBackground.length + liveRuns.length;
  const hasActivity = subagents.length > 0 || liveBackground.length > 0;
  const hasSwarms = swarms.length > 0;
  const hasPr = openPrs.length > 0;
  const canOpen = hasActivity || hasSwarms || hasPr;
  const available = {
    activity: hasActivity,
    swarms: hasSwarms,
    pr: hasPr,
  } satisfies Record<SidePanelTab, boolean>;
  const effectiveTab: SidePanelTab = available[tab]
    ? tab
    : (TAB_ORDER.find((t) => available[t]) ?? "activity");
  const swarmStatus = swarms.find((s) => s.status === "blocked" || s.status === "asking")?.status;
  const swarmIndicator = swarmStatus ?? (swarms.some(isLiveMember) ? "working" : null);

  const blockedCount = urgentSubagents.filter((s) => s.status === "blocked").length;
  const askingCount = urgentSubagents.length - blockedCount;
  const indicatorStatus: SubagentStatus | null =
    blockedCount > 0 ? "blocked" : askingCount > 0 ? "asking" : activeCount > 0 ? "working" : null;

  const toggleMode: ToggleMode =
    blockedCount > 0 || askingCount > 0 ? "urgent" : activeCount > 0 ? "active" : "idle";

  let toggleLabel = "";
  if (blockedCount > 0) {
    toggleLabel = `${blockedCount} needs you`;
  } else if (askingCount > 0) {
    toggleLabel = `${askingCount} asking`;
  }

  let toggleDetail = "";
  if (toggleLabel) {
    toggleDetail = toggleLabel;
  } else if (activeCount > 0) {
    toggleDetail = `${activeCount} active`;
  } else if (openPrs.length === 1 && openPrs[0]) {
    toggleDetail = `PR #${openPrs[0].number}`;
  } else if (openPrs.length > 1) {
    toggleDetail = `${openPrs.length} pull requests`;
  } else if (finishedSubagents.length > 0) {
    toggleDetail = `${finishedSubagents.length} ${finishedSubagents.length === 1 ? "subagent" : "subagents"}`;
  }

  return {
    urgentSubagents,
    runningSubagents,
    finishedSubagents,
    liveBackground,
    activeCount,
    hasActivity,
    hasSwarms,
    swarmIndicator,
    liveSwarmCount: swarms.filter(isLiveMember).length,
    hasPr,
    canOpen,
    effectiveTab,
    indicatorStatus,
    toggleMode,
    toggleLabel,
    toggleDetail,
  };
}

function PrStateIcon({ state }: { state?: PrTabState }) {
  switch (state) {
    case "merged":
      return <GitMerge size={13} className="side-panel-pr-icon" data-pr-state="merged" />;
    case "closed":
      return (
        <GitPullRequestClosed size={13} className="side-panel-pr-icon" data-pr-state="closed" />
      );
    case "draft":
      return <GitPullRequestDraft size={13} className="side-panel-pr-icon" data-pr-state="draft" />;
    default:
      return (
        <GitPullRequest
          size={13}
          className="side-panel-pr-icon"
          data-pr-state={state ?? undefined}
        />
      );
  }
}

function UrgentSubagentCard({
  subagent,
  onFocus,
}: {
  subagent: SubagentInfo;
  onFocus: (id: string) => void;
}) {
  const reachable = subagent.status !== "closed";
  const label = subagent.status === "blocked" ? "Needs you" : "Asking";
  return (
    <button
      type="button"
      className="panel-card-urgent"
      data-status={subagent.status}
      disabled={!reachable}
      title={reachable ? `Go to ${subagent.agentName}'s pane` : undefined}
      onClick={() => onFocus(subagent.id)}
    >
      <div className="panel-row-head">
        <AgentMark agentId={subagent.agentId} name={subagent.agentName} />
        <span className="panel-item-title">{subagent.title}</span>
        <span className="panel-urgent-label">{label}</span>
        {reachable && <ArrowUpRight size={12} className="panel-item-action" />}
      </div>
      {subagent.activity && <div className="panel-urgent-detail">{subagent.activity}</div>}
      {subagent.branch && (
        <div className="panel-branch mono" title={`Works on branch ${subagent.branch}`}>
          <GitBranch size={10} />
          <span>{subagent.branch.replace(/^claudesaurus\//, "")}</span>
        </div>
      )}
    </button>
  );
}

function RunningSubagentRow({
  subagent,
  now,
  onFocus,
}: {
  subagent: SubagentInfo;
  now: number;
  onFocus: (id: string) => void;
}) {
  const elapsed = formatCompactDuration(Math.max(0, now - subagent.startedAt));
  const detail = subagent.activity ?? (subagent.status === "starting" ? "Starting…" : "Working…");
  return (
    <button
      type="button"
      className="panel-row-running"
      data-status={subagent.status}
      title={`Go to ${subagent.agentName}'s pane`}
      onClick={() => onFocus(subagent.id)}
    >
      <div className="panel-row-head">
        <span className="agent-mark-wrap">
          <AgentMark agentId={subagent.agentId} name={subagent.agentName} />
          <span className="status-dot" />
        </span>
        <span className="panel-item-title">{subagent.title}</span>
        <span className="panel-row-time">{elapsed}</span>
        <ArrowUpRight size={12} className="panel-item-action" />
      </div>
      <div className="panel-row-sub">
        <span className="panel-row-detail mono">{detail}</span>
        {subagent.branch && (
          <span className="panel-branch mono" title={`Works on branch ${subagent.branch}`}>
            <GitBranch size={10} />
            <span>{subagent.branch.replace(/^claudesaurus\//, "")}</span>
          </span>
        )}
      </div>
    </button>
  );
}

function RunningBackgroundRow({
  command,
  now,
  onJump,
}: {
  command: BackgroundCommand;
  now: number;
  onJump: (id: string) => void;
}) {
  const name = command.description ?? command.command?.split("\n")[0] ?? "Command";
  const detail =
    command.description && command.command
      ? command.command.split("\n")[0]
      : command.awaited
        ? "Waiting on it"
        : "Running in background";
  const elapsed = formatCompactDuration(Math.max(0, now - command.startedAt));
  return (
    <button
      type="button"
      className="panel-row-running"
      data-status="working"
      title="Scroll to command"
      onClick={() => onJump(command.id)}
    >
      <div className="panel-row-head">
        <span className="agent-mark-wrap">
          <span className="agent-mark">
            <SquareTerminal size={13} />
          </span>
          <span className="status-dot" />
        </span>
        <span className="panel-item-title">{name}</span>
        <span className="panel-row-time">{elapsed}</span>
        <CornerDownRight size={12} className="panel-item-action" />
      </div>
      <div className="panel-row-sub">
        <span className="panel-row-detail mono">{detail}</span>
      </div>
    </button>
  );
}

function FinishedSubagentRow({
  subagent,
  onFocus,
}: {
  subagent: SubagentInfo;
  onFocus: (id: string) => void;
}) {
  const reachable = subagent.status !== "closed";
  const duration = subagent.endedAt
    ? formatCompactDuration(Math.max(0, subagent.endedAt - subagent.startedAt))
    : null;
  return (
    <button
      type="button"
      className="panel-row-finished"
      data-status={subagent.status}
      disabled={!reachable}
      title={reachable ? `Go to ${subagent.agentName}'s pane` : undefined}
      onClick={() => onFocus(subagent.id)}
    >
      <AgentMark agentId={subagent.agentId} name={subagent.agentName} />
      <span className="panel-finished-title">{subagent.title}</span>
      {duration && <span className="panel-row-time">{duration}</span>}
      {subagent.status === "done" ? (
        <Check size={13} className="panel-finished-glyph" aria-label="Done" />
      ) : subagent.status === "failed" ? (
        <X size={13} className="panel-finished-glyph" aria-label="Failed" />
      ) : (
        <span className="panel-finished-state">
          {subagent.status === "cancelled" ? "Stopped" : "Closed"}
        </span>
      )}
      {reachable && <ArrowUpRight size={12} className="panel-item-action" />}
    </button>
  );
}

function PrFrame({ reference, onEscape }: { reference: PullRequestRef; onEscape: () => void }) {
  const frameRef = useRef<HTMLIFrameElement>(null);
  const referenceRef = useRef(reference);
  const onEscapeRef = useRef(onEscape);
  const loadedRef = useRef(false);
  const [frameReady, setFrameReady] = useState(false);
  const actions = useActions();
  referenceRef.current = reference;
  onEscapeRef.current = onEscape;

  const [initialSrc] = useState(() => {
    const theme = currentTerminalTheme();
    return theme
      ? `../pr/index.html?theme=${encodeURIComponent(encodeThemeParam(theme))}`
      : "../pr/index.html";
  });

  const postTheme = useCallback((theme: TerminalTheme | null) => {
    if (!theme) return;
    frameRef.current?.contentWindow?.postMessage({ channel: PR_THEME_EVENT, theme }, "*");
  }, []);

  useEffect(() => {
    if (!loadedRef.current) return;
    const context: PrContext = {
      reference: { repository: reference.repository, number: reference.number },
      openedFromChat: true,
    };
    frameRef.current?.contentWindow?.postMessage(
      { channel: PR_FRAME_EVENT, event: "target", context },
      "*",
    );
  }, [reference.repository, reference.number]);

  useEffect(() => {
    const unsubscribeTheme = onTerminalTheme(postTheme);

    const onMessage = (event: MessageEvent) => {
      const targetWindow = frameRef.current?.contentWindow;
      if (!targetWindow || event.source !== targetWindow) return;
      const parsed = PrFrameRequestSchema.safeParse(event.data);
      if (!parsed.success) return;
      const req = parsed.data;

      if (req.op === "copy") {
        if (window.claudesaurusPr) window.claudesaurusPr.copy(req.text);
        else actions.copy(req.text);
        return;
      }
      if (req.op === "quit") {
        actions.quit();
        return;
      }
      if (req.op === "state") {
        actions.setPrState(req.reference, req.state);
        return;
      }
      if (req.op === "escape") {
        onEscapeRef.current();
        return;
      }
      if (req.op === "toggle") {
        actions.toggleSidePanel();
        return;
      }

      const replyOk = (
        id: number,
        value: PrContext | PrHandoffResult | ReturnType<PullRequestApi[PullRequestMethod]>,
      ) => {
        targetWindow.postMessage({ channel: PR_FRAME_REPLY, id, ok: true, value }, "*");
      };
      const replyError = (id: number, error: string) => {
        targetWindow.postMessage({ channel: PR_FRAME_REPLY, id, ok: false, error }, "*");
      };

      if (req.op === "target") {
        loadedRef.current = true;
        setFrameReady(true);
        postTheme(currentTerminalTheme());
        replyOk(req.id, { reference: referenceRef.current, openedFromChat: true });
        return;
      }

      const bridge = window.claudesaurusPr;
      if (!bridge) {
        replyError(req.id, "The pull request viewer is not connected to Claudesaurus.");
        return;
      }

      if (req.op === "call") {
        // SAFETY: PrFrameRequestSchema validates req.method and the main process checks all inputs.
        bridge
          .call(req.method, req.input as never)
          .then((value) => replyOk(req.id, value))
          .catch((error: Error) => replyError(req.id, error.message || String(error)));
        return;
      }

      bridge
        .handoff(req.input)
        .then((value) => replyOk(req.id, value))
        .catch((error: Error) => replyError(req.id, error.message || String(error)));
    };

    window.addEventListener("message", onMessage);
    return () => {
      window.removeEventListener("message", onMessage);
      unsubscribeTheme();
    };
  }, [actions, postTheme]);

  return (
    <div className="side-panel-pr-stage">
      {!frameReady && (
        <div className="side-panel-pr-skeleton" aria-hidden="true">
          <div className="skeleton-line short" />
          <div className="skeleton-line title" />
          <div className="skeleton-line medium" />
          <div className="skeleton-block" />
        </div>
      )}
      <iframe
        ref={frameRef}
        className="side-panel-pr-frame"
        data-ready={frameReady ? "" : undefined}
        title={`Pull request ${reference.repository}#${reference.number}`}
        src={initialSrc}
        onLoad={() => {
          loadedRef.current = true;
          postTheme(currentTerminalTheme());
        }}
      />
    </div>
  );
}

function useSwarms() {
  const items = useAppState((s) => s.swarmItems);
  const subagents = useAppState((s) => s.subagents);
  const workflows = useAppState((s) => s.workflows);
  const agent = useAppState((s) => s.agent);
  return useMemo(
    () => deriveSwarms(items, subagents, workflows, agent),
    [items, subagents, workflows, agent],
  );
}

export const SidePanelToggle = memo(function SidePanelToggle() {
  const subagents = useAppState((s) => s.subagents);
  const background = useAppState((s) => s.background);
  const openPrs = useAppState((s) => s.openPrs);
  const sidePanelOpen = useAppState((s) => s.sidePanelOpen);
  const sidePanelTab = useAppState((s) => s.sidePanelTab);
  const swarms = useSwarms();
  const actions = useActions();

  const derived = useMemo(
    () => deriveSidePanel(subagents, background, openPrs, sidePanelTab, swarms),
    [subagents, background, openPrs, sidePanelTab, swarms],
  );

  if (!derived.canOpen || sidePanelOpen) return null;

  const tooltip = derived.toggleDetail
    ? `Open side panel · ${derived.toggleDetail} (${SHORTCUT_LABEL})`
    : `Open side panel (${SHORTCUT_LABEL})`;

  if (derived.toggleMode === "urgent") {
    return (
      <button
        type="button"
        className="chip side-panel-toggle"
        data-mode="urgent"
        data-status={derived.indicatorStatus ?? undefined}
        title={tooltip}
        aria-label={tooltip}
        onClick={() => actions.openSidePanel()}
      >
        <span className="status-dot" />
        <span>{derived.toggleLabel}</span>
        <PanelRightOpen size={13} className="dim" />
      </button>
    );
  }

  return (
    <button
      type="button"
      className="icon-button side-panel-toggle"
      data-mode={derived.toggleMode}
      data-status={derived.indicatorStatus ?? undefined}
      title={tooltip}
      aria-label={tooltip}
      onClick={() => actions.openSidePanel()}
    >
      <PanelRightOpen size={15} />
      {derived.toggleMode === "active" && <span className="status-dot" />}
    </button>
  );
});

export const SidePanel = memo(function SidePanel() {
  const subagents = useAppState((s) => s.subagents);
  const background = useAppState((s) => s.background);
  const items = useAppState((s) => s.swarmItems);
  const openPrs = useAppState((s) => s.openPrs);
  const openPr = useAppState((s) => s.openPr);
  const prStates = useAppState((s) => s.prStates);
  const sidePanelOpen = useAppState((s) => s.sidePanelOpen);
  const sidePanelTab = useAppState((s) => s.sidePanelTab);
  const selectedSwarm = useAppState((s) => s.swarm);
  const swarms = useSwarms();
  const actions = useActions();

  const [widths, setWidths] = useState<Record<SidePanelTab, number>>(() => ({
    activity: readStoredWidth(STORAGE_ACTIVITY_WIDTH, ACTIVITY_DEFAULT_WIDTH),
    swarms: readStoredWidth(STORAGE_SWARMS_WIDTH, SWARMS_DEFAULT_WIDTH),
    pr: readStoredWidth(STORAGE_PR_WIDTH, defaultPrWidth()),
  }));
  const [dragging, setDragging] = useState(false);

  const derived = useMemo(
    () => deriveSidePanel(subagents, background, openPrs, sidePanelTab, swarms),
    [subagents, background, openPrs, sidePanelTab, swarms],
  );

  const hasRunning =
    sidePanelOpen &&
    ((derived.effectiveTab === "activity" &&
      (derived.runningSubagents.length > 0 || derived.liveBackground.length > 0)) ||
      (derived.effectiveTab === "swarms" && derived.liveSwarmCount > 0));
  const now = useNow(hasRunning);

  const closeIfNarrow = useCallback(() => {
    if (sidePanelOpen && isNarrowOverlay(derived.effectiveTab)) {
      actions.closeSidePanel();
    }
  }, [actions, derived.effectiveTab, sidePanelOpen]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (
        derived.canOpen &&
        (event.metaKey || event.ctrlKey) &&
        !event.altKey &&
        !event.shiftKey &&
        event.key === "."
      ) {
        event.preventDefault();
        actions.toggleSidePanel();
        return;
      }
      if (
        sidePanelOpen &&
        event.key === "Escape" &&
        !event.metaKey &&
        !event.ctrlKey &&
        !event.altKey &&
        isNarrowOverlay(derived.effectiveTab)
      ) {
        event.preventDefault();
        event.stopPropagation();
        actions.closeSidePanel();
      }
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [actions, derived.canOpen, derived.effectiveTab, sidePanelOpen]);

  if (!derived.canOpen) return null;
  if (!sidePanelOpen && openPr === null) return null;

  const width = clampWidth(derived.effectiveTab, widths[derived.effectiveTab]);
  const style: PanelStyle = { "--panel-width": `${width}px` };

  function updateWidth(tab: SidePanelTab, next: number) {
    const clamped = clampWidth(tab, next);
    setWidths((current) => ({ ...current, [tab]: clamped }));
    writeStoredWidth(STORAGE_WIDTHS[tab], clamped);
  }

  function startResize(event: PointerEvent<HTMLHRElement>) {
    event.preventDefault();
    const target = event.currentTarget;
    target.setPointerCapture(event.pointerId);
    const startX = event.clientX;
    const startWidth = width;
    const tab = derived.effectiveTab;
    let latest = startWidth;
    setDragging(true);

    const onMove = (moveEvent: globalThis.PointerEvent) => {
      latest = clampWidth(tab, startWidth + (startX - moveEvent.clientX));
      setWidths((current) => ({ ...current, [tab]: latest }));
    };
    const stop = () => {
      setDragging(false);
      writeStoredWidth(STORAGE_WIDTHS[tab], latest);
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", stop);
      window.removeEventListener("pointercancel", stop);
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", stop);
    window.addEventListener("pointercancel", stop);
  }

  function onResizerKeyDown(event: ReactKeyboardEvent<HTMLHRElement>) {
    const step = event.shiftKey ? 64 : 24;
    if (event.key === "ArrowLeft") {
      event.preventDefault();
      updateWidth(derived.effectiveTab, width + step);
    } else if (event.key === "ArrowRight") {
      event.preventDefault();
      updateWidth(derived.effectiveTab, width - step);
    }
  }

  function jumpToBackground(id: string) {
    document
      .querySelector(`[data-tool="${CSS.escape(rootOf(items, id) ?? id)}"]`)
      ?.scrollIntoView({ block: "center" });
    closeIfNarrow();
  }

  const numberCounts = new Map<number, number>();
  for (const pr of openPrs) {
    numberCounts.set(pr.number, (numberCounts.get(pr.number) ?? 0) + 1);
  }
  const activePrKey = openPr ? prKey(openPr) : null;
  const maxWidth =
    derived.effectiveTab === "pr"
      ? Math.max(PR_MIN_WIDTH, window.innerWidth - CHAT_MIN_WIDTH)
      : derived.effectiveTab === "swarms"
        ? clampWidth("swarms", SWARMS_MAX_WIDTH)
        : ACTIVITY_MAX_WIDTH;

  return (
    <>
      {sidePanelOpen && (
        <button
          type="button"
          className="side-panel-scrim"
          data-tab={derived.effectiveTab}
          aria-label="Close side panel"
          tabIndex={-1}
          onClick={actions.closeSidePanel}
        />
      )}
      <aside
        className="side-panel"
        aria-label="Side panel"
        data-tab={derived.effectiveTab}
        data-dragging={dragging ? "" : undefined}
        hidden={!sidePanelOpen}
        style={style}
      >
        <hr
          tabIndex={0}
          className="side-panel-resizer"
          aria-orientation="vertical"
          aria-label="Resize side panel"
          aria-valuemin={MIN_WIDTHS[derived.effectiveTab]}
          aria-valuemax={maxWidth}
          aria-valuenow={Math.round(width)}
          onPointerDown={startResize}
          onKeyDown={onResizerKeyDown}
          onDoubleClick={() => {
            updateWidth(derived.effectiveTab, DEFAULT_WIDTHS[derived.effectiveTab]());
          }}
        />
        <div className="side-panel-header">
          <div className="side-panel-tabs" role="tablist">
            {derived.hasActivity && (
              <button
                type="button"
                role="tab"
                aria-selected={derived.effectiveTab === "activity"}
                className="side-panel-tab"
                data-active={derived.effectiveTab === "activity" ? "" : undefined}
                data-status={derived.indicatorStatus ?? undefined}
                onClick={() => actions.setSidePanelTab("activity")}
              >
                {derived.indicatorStatus && <span className="status-dot" />}
                <span>Activity</span>
                {derived.hasPr && derived.activeCount > 0 && (
                  <span className="side-panel-badge">{derived.activeCount}</span>
                )}
              </button>
            )}
            {derived.hasSwarms && (
              <button
                type="button"
                role="tab"
                aria-selected={derived.effectiveTab === "swarms"}
                className="side-panel-tab"
                data-active={derived.effectiveTab === "swarms" ? "" : undefined}
                data-status={derived.swarmIndicator ?? undefined}
                onClick={() => actions.setSidePanelTab("swarms")}
              >
                {derived.swarmIndicator && <span className="status-dot" />}
                <span>Swarms</span>
                {swarms.length > 1 && <span className="side-panel-badge">{swarms.length}</span>}
              </button>
            )}
            {openPrs.map((pr) => {
              const key = prKey(pr);
              const active = derived.effectiveTab === "pr" && key === activePrKey;
              const duplicateNumber = (numberCounts.get(pr.number) ?? 0) > 1;
              const shortRepo = pr.repository.split("/").at(-1) ?? pr.repository;
              const label = duplicateNumber ? `${shortRepo}#${pr.number}` : `#${pr.number}`;
              return (
                <div
                  key={key}
                  className="side-panel-tab-group"
                  data-active={active ? "" : undefined}
                >
                  <button
                    type="button"
                    role="tab"
                    aria-selected={active}
                    className="side-panel-tab"
                    data-active={active ? "" : undefined}
                    title={key}
                    onClick={() => actions.selectPr(key)}
                  >
                    <PrStateIcon state={prStates[key]} />
                    <span>{label}</span>
                  </button>
                  <button
                    type="button"
                    className="side-panel-tab-close"
                    title={`Close ${key}`}
                    aria-label={`Close pull request ${key}`}
                    onClick={() => actions.closePr(key)}
                  >
                    <X size={12} />
                  </button>
                </div>
              );
            })}
          </div>

          <div className="side-panel-actions">
            <button
              type="button"
              className="icon-button"
              title={`Collapse side panel (${SHORTCUT_LABEL})`}
              aria-label={`Collapse side panel (${SHORTCUT_LABEL})`}
              onClick={actions.closeSidePanel}
            >
              <PanelRightClose size={15} />
            </button>
          </div>
        </div>

        <div className="side-panel-body">
          {derived.hasActivity && (
            <div className="side-panel-activity" hidden={derived.effectiveTab !== "activity"}>
              {derived.urgentSubagents.length > 0 && (
                <section className="panel-section">
                  <div className="panel-section-title">
                    <span>Needs attention</span>
                    <span className="panel-section-count">{derived.urgentSubagents.length}</span>
                  </div>
                  {derived.urgentSubagents.map((sub) => (
                    <UrgentSubagentCard
                      key={sub.id}
                      subagent={sub}
                      onFocus={actions.focusSubagent}
                    />
                  ))}
                </section>
              )}

              {(derived.runningSubagents.length > 0 || derived.liveBackground.length > 0) && (
                <section className="panel-section">
                  <div className="panel-section-title">
                    <span>Running</span>
                    <span className="panel-section-count">
                      {derived.runningSubagents.length + derived.liveBackground.length}
                    </span>
                  </div>
                  {derived.runningSubagents.map((sub) => (
                    <RunningSubagentRow
                      key={sub.id}
                      subagent={sub}
                      now={now}
                      onFocus={actions.focusSubagent}
                    />
                  ))}
                  {derived.liveBackground.map((cmd) => (
                    <RunningBackgroundRow
                      key={cmd.id}
                      command={cmd}
                      now={now}
                      onJump={jumpToBackground}
                    />
                  ))}
                </section>
              )}

              {derived.finishedSubagents.length > 0 && (
                <section className="panel-section">
                  <div className="panel-section-title">
                    <span>Finished</span>
                    <span className="panel-section-count">{derived.finishedSubagents.length}</span>
                  </div>
                  {derived.finishedSubagents.map((sub) => (
                    <FinishedSubagentRow
                      key={sub.id}
                      subagent={sub}
                      onFocus={actions.focusSubagent}
                    />
                  ))}
                </section>
              )}
            </div>
          )}

          {derived.hasSwarms && derived.effectiveTab === "swarms" && (
            <SwarmsView
              swarms={swarms}
              selected={selectedSwarm}
              now={now}
              onJump={jumpToBackground}
            />
          )}

          {openPr && (
            <div className="side-panel-pr" hidden={derived.effectiveTab !== "pr"}>
              <PrFrame reference={openPr} onEscape={closeIfNarrow} />
            </div>
          )}
        </div>
      </aside>
    </>
  );
});
