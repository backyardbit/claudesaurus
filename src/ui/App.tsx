import type { PlanEntry } from "@agentclientprotocol/sdk";
import {
  ArrowDown,
  Circle,
  CircleCheck,
  CircleDashed,
  KeyRound,
  RefreshCw,
  RotateCw,
} from "lucide-react";
import { memo, useCallback, useLayoutEffect, useRef, useState } from "react";
import type { AuthRequest } from "../shared/protocol";
import { isLive } from "../shared/subagents";
import { Celebration } from "./components/Celebration";
import { CopyButton } from "./components/CodeBlock";
import { Composer } from "./components/Composer";
import { StandingDinosaur } from "./components/Dinosaur";
import { Minimap } from "./components/Minimap";
import { Popover } from "./components/Popover";
import { Question } from "./components/Question";
import { SidePanel, SidePanelToggle } from "./components/SidePanel";
import { Timeline } from "./components/Timeline";
import { Transcript } from "./components/Transcript";
import { Working } from "./components/Working";
import { shortPath } from "./format";

import { useActions, useAppState } from "./store";

const scrollGutters = new URLSearchParams(window.location.search).get("scrollGutters") === "1";
const FOLLOW_MARGIN = 24;
const SENT_MARGIN = 16;

function scrollsItself(target: EventTarget, deltaY: number, within: Element) {
  for (
    let at = target instanceof Element ? target : null;
    at && at !== within;
    at = at.parentElement
  ) {
    const room = deltaY < 0 ? at.scrollTop : at.scrollHeight - at.clientHeight - at.scrollTop;
    if (room > 0 && /auto|scroll/.test(getComputedStyle(at).overflowY)) return true;
  }
  return false;
}

function AuthPrompt({ agentName, auth }: { agentName: string; auth: AuthRequest }) {
  const actions = useActions();
  return (
    <div className="permission auth">
      <div className="permission-title">
        <KeyRound size={15} />
        <span>Sign in to {agentName}</span>
      </div>
      <div className="dim auth-status">
        {auth.status ?? `${agentName} needs you to sign in before it can start. Pick how:`}
      </div>
      {auth.command && (
        <div className="auth-command">
          <code>{auth.command}</code>
          <CopyButton text={auth.command} label="Command copied" />
        </div>
      )}
      <div className="permission-options">
        {auth.methods.map((m, i) => (
          <button
            type="button"
            key={m.id}
            className={i === 0 ? "button primary" : "button"}
            title={m.description ?? undefined}
            onClick={() => actions.authenticate(m.id)}
          >
            <kbd>{i + 1}</kbd> {m.name}
          </button>
        ))}
        <button type="button" className="button" onClick={actions.retryAuth}>
          <RotateCw size={13} /> Try again
        </button>
      </div>
    </div>
  );
}

const planIcon = (status: PlanEntry["status"]) =>
  status === "completed" ? (
    <CircleCheck size={14} className="plan-done" />
  ) : status === "in_progress" ? (
    <CircleDashed size={14} className="plan-active" />
  ) : (
    <Circle size={14} className="dim" />
  );

const PlanPill = memo(function PlanPill({ plan }: { plan: PlanEntry[] }) {
  const done = plan.filter((e) => e.status === "completed").length;
  if (done === plan.length) return null;
  const current =
    plan.find((e) => e.status === "in_progress") ??
    plan.find((e) => e.status === "pending") ??
    plan.at(-1);
  if (!current) return null;
  return (
    <div className="plan-pill">
      <Popover
        align="right"
        trigger={(toggle) => (
          <button type="button" className="chip plan" onClick={toggle}>
            {planIcon(current.status)}
            <span className="plan-current">{current.content}</span>
            <span className="dim">
              {done}/{plan.length}
            </span>
          </button>
        )}
      >
        <div className="menu-title">Todo</div>
        <div className="plan-list">
          {plan.map((e) => (
            <div key={e.content} className={`plan-entry ${e.status}`}>
              {planIcon(e.status)}
              <span>{e.content}</span>
            </div>
          ))}
        </div>
      </Popover>
    </div>
  );
});

const Conversation = memo(function Conversation({
  transcript,
  agentName,
}: {
  transcript: boolean;
  agentName: string;
}) {
  const items = useAppState((s) => s.items);
  const permissions = useAppState((s) => s.permissions);
  const running = useAppState((s) => s.running);
  return transcript ? (
    <Transcript items={items} permissions={permissions} agent={agentName} />
  ) : (
    <Timeline items={items} permissions={permissions} running={running} />
  );
});

export function App() {
  const phase = useAppState((s) => s.phase);
  const failure = useAppState((s) => s.failure);
  const hasItems = useAppState((s) => s.items.length > 0);
  const lastUserId = useAppState((s) => {
    const last = s.items.at(-1);
    return last?.kind === "user" ? last.id : null;
  });
  const questions = useAppState((s) => s.questions);
  const running = useAppState((s) => s.running);
  const turnStartedAt = useAppState((s) => s.turnStartedAt);
  const plan = useAppState((s) => s.plan);
  const toast = useAppState((s) => s.toast);
  const session = useAppState((s) => s.session);
  const account = useAppState((s) => s.account);
  const connectingDetail = useAppState((s) => s.connectingDetail);
  const agentName = useAppState((s) => s.agent?.name ?? "The agent");
  const auth = useAppState((s) => (s.phase === "auth" ? s.auth : null));
  const celebration = useAppState((s) => s.celebration);
  const updateVersion = useAppState((s) => s.updateVersion);
  const { connectors, checking, updatingAll } = useAppState((s) => s.connectors);
  const pending = connectors.filter((item) => item.status !== "current");
  const updating = updatingAll || pending.some((item) => item.status === "installing");
  const retry = pending.some((item) => item.status === "failed");
  const nextChat = useAppState(
    (s) => s.session && !s.session.features.resume && s.items.length > 0,
  );
  const busy = useAppState(
    (s) =>
      s.running ||
      s.switching ||
      s.replaying ||
      s.phase === "connecting" ||
      s.background.some((c) => c.endedAt === null) ||
      s.subagents.some(isLive),
  );
  const updates = [
    ...(updateVersion ? [`Claudesaurus v${updateVersion}`] : []),
    ...pending.map((item) => `${item.name} ${item.changes.join(", ")}`),
  ];
  const deferred = nextChat && pending.every((item) => item.status === "reconnect");
  const showUpdates = updates.length > 0 || updating;
  const hasPanelToggle = useAppState(
    (s) =>
      !s.sidePanelOpen &&
      (s.subagents.length > 0 ||
        s.background.some((c) => c.endedAt === null) ||
        s.openPrs.length > 0),
  );
  const actions = useActions();

  const scroller = useRef<HTMLDivElement>(null);
  const dock = useRef<HTMLDivElement>(null);
  const column = useRef<HTMLDivElement>(null);
  const end = useRef<HTMLDivElement>(null);
  const following = useRef(true);
  const awayRef = useRef(false);
  const endTopRef = useRef(0);
  const viewHeightRef = useRef(0);
  const sentMessage = useRef<string | null>(null);
  const [transcript, setTranscript] = useState(false);
  const [away, setAway] = useState(false);
  const toggleTranscript = useCallback(() => setTranscript((v) => !v), []);

  const setAwayState = useCallback((next: boolean) => {
    if (awayRef.current === next) return;
    awayRef.current = next;
    setAway(next);
  }, []);

  const follow = useCallback(() => {
    const view = scroller.current;
    const marker = end.current;
    if (!view || !marker) return;
    const height = view.clientHeight;
    const bottom = marker.offsetTop;
    viewHeightRef.current = height;
    endTopRef.current = bottom;
    if (!following.current) return;
    if (bottom <= view.scrollTop + height - FOLLOW_MARGIN) return;
    view.scrollTop = bottom - height + FOLLOW_MARGIN;
  }, []);

  useLayoutEffect(() => {
    const view = scroller.current;
    const justSent = running && lastUserId !== null && lastUserId !== sentMessage.current;
    if (lastUserId !== null) sentMessage.current = lastUserId;
    if (justSent && view) {
      const users = view.querySelectorAll<HTMLElement>(".user");
      const sent = users.item(users.length - 1);
      following.current = true;
      setAwayState(false);
      if (sent) {
        const top = sent.getBoundingClientRect().top - view.getBoundingClientRect().top;
        view.scrollTop = view.scrollTop + top - SENT_MARGIN;
      }
    }
  }, [lastUserId, running, setAwayState]);

  useLayoutEffect(() => {
    const view = scroller.current;
    const dockEl = dock.current;
    if (!column.current || !view) return;
    follow();
    const observer = new ResizeObserver(follow);
    observer.observe(column.current, { box: "border-box" });
    observer.observe(view, { box: "border-box" });
    const onScroll = () => {
      following.current =
        endTopRef.current <= view.scrollTop + viewHeightRef.current + FOLLOW_MARGIN;
      setAwayState(!following.current);
    };
    const onDockWheel = (event: WheelEvent) => {
      if (!dockEl || !event.target || scrollsItself(event.target, event.deltaY, dockEl)) return;
      view.scrollTop += event.deltaY;
    };
    view.addEventListener("scroll", onScroll, { passive: true });
    dockEl?.addEventListener("wheel", onDockWheel, { passive: true });
    return () => {
      observer.disconnect();
      view.removeEventListener("scroll", onScroll);
      dockEl?.removeEventListener("wheel", onDockWheel);
    };
  }, [follow, setAwayState]);

  return (
    <div className="app">
      <div
        className="chat-main"
        data-scroll-gutters={scrollGutters || undefined}
        data-transcript={transcript || undefined}
        data-has-top-corner={showUpdates || hasPanelToggle ? "" : undefined}
      >
        <div
          className="chat-viewport"
          onWheel={(event) => {
            if (scrollGutters && event.target === event.currentTarget && scroller.current)
              scroller.current.scrollTop += event.deltaY;
          }}
        >
          <div className="scroller" ref={scroller}>
            <div className={running && hasItems ? "column reserve" : "column"} ref={column}>
              {!hasItems && phase !== "failed" && (
                <div className="welcome">
                  <StandingDinosaur />
                  <h1>Claudesaurus</h1>
                  {session && <p className="mono dim">{shortPath(session.cwd)}</p>}
                  {account && <p className="dim">{account.label}</p>}
                  {phase === "connecting" && connectingDetail && (
                    <p className="dim">{connectingDetail}</p>
                  )}
                  <p className="dim hints">
                    <kbd>/</kbd> commands · <kbd>enter</kbd> send · <kbd>shift</kbd>+
                    <kbd>enter</kbd> new line · <kbd>esc</kbd> stop · <kbd>ctrl</kbd>+<kbd>q</kbd>{" "}
                    quit
                  </p>
                </div>
              )}
              <Conversation transcript={transcript} agentName={agentName} />
              {questions.map((q) => (
                <Question key={q.requestId} question={q} />
              ))}
              {running && turnStartedAt !== null && <Working since={turnStartedAt} />}
              {auth && <AuthPrompt agentName={agentName} auth={auth} />}
              {phase === "failed" && (
                <div className="notice error fatal">
                  <div>
                    <strong>{agentName} stopped</strong>
                    <pre>{failure}</pre>
                    <div className="dim">
                      Choose another model, or press <kbd>ctrl</kbd>+<kbd>q</kbd> to quit and start
                      claudesaurus again.
                    </div>
                  </div>
                </div>
              )}
              <div ref={end} />
            </div>
          </div>
          <Minimap scroller={scroller} column={column} transcript={transcript} />
        </div>
        <div className="dock" ref={dock}>
          {away && (
            <button
              type="button"
              className="chip jump"
              aria-label="Latest"
              title={scrollGutters ? "Jump to latest" : undefined}
              onClick={() => {
                following.current = true;
                setAwayState(false);
                follow();
              }}
            >
              <ArrowDown size={13} /> <span>Latest</span>
            </button>
          )}
          <PlanPill plan={plan} />
          <Composer toggleTranscript={toggleTranscript} />
        </div>
        {toast && <div className="toast">{toast}</div>}
        {(showUpdates || hasPanelToggle) && (
          <div className="top-corner">
            {showUpdates && (
              <button
                type="button"
                className="chip update-toast-action update-all"
                disabled={busy || checking || updating || !!deferred}
                title={[
                  ...updates,
                  deferred
                    ? "Applies on next launch"
                    : busy
                      ? "Wait for active work to finish"
                      : updateVersion
                        ? "Restart and resume this chat"
                        : "Update connectors",
                ].join("\n")}
                onClick={actions.updateAll}
              >
                <RefreshCw size={13} />
                {updating
                  ? "Updating…"
                  : deferred
                    ? "Next launch"
                    : retry
                      ? "Retry updates"
                      : "Update all"}
                {!updating && !deferred && <span>{updates.length}</span>}
              </button>
            )}
            <SidePanelToggle />
          </div>
        )}
      </div>
      <SidePanel />
      {celebration && (
        <Celebration key={celebration.id} pr={celebration.pr} onEnd={actions.endCelebration} />
      )}
    </div>
  );
}
