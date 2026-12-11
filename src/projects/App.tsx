import { ArrowLeft, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import type { ProjectMessage, ProjectSummary, ProjectThreadSection } from "../shared/projects";
import { formatAge } from "../ui/format";
import { projects, useLoad, useTimeline } from "./data";
import { MessageRow, OpenThreadContext, SessionCard, STATUS_LABELS, StatusBadge } from "./Message";

const REFRESH_MS = 20_000;
type View = { kind: "messages" } | { kind: "threads" } | { kind: "thread"; threadId: string };

function Problem({ text }: { text: string }) {
  return <div className="problem">{text}</div>;
}

function Messages({ project, tick, now }: { project: ProjectSummary; tick: number; now: number }) {
  const timeline = useTimeline(project.id, tick);
  return (
    <div className="scroller scroller-latest">
      {timeline.error && <Problem text={timeline.error} />}
      {timeline.loaded && timeline.messages.length === 0 && (
        <div className="empty">No messages in this project yet.</div>
      )}
      {timeline.messages.map((message) => (
        <MessageRow
          key={message.id}
          message={message}
          coordinatorSessionId={project.coordinatorSessionId}
          now={now}
          inThread={false}
        />
      ))}
      {timeline.hasEarlier && (
        <button
          type="button"
          className="button earlier"
          disabled={timeline.loadingEarlier}
          onClick={timeline.loadEarlier}
        >
          {timeline.loadingEarlier ? "Loading…" : "Load earlier messages"}
        </button>
      )}
      {!timeline.loaded && timeline.loading && <div className="empty">Loading messages…</div>}
    </div>
  );
}

const firstLine = (body: string) => body.split("\n").find((line) => line.trim()) ?? "";

function ThreadRow({ thread, now }: { thread: ProjectMessage; now: number }) {
  return (
    <div className="thread-row-body">
      <div className="thread-row-title">{firstLine(thread.body)}</div>
      <div className="thread-row-meta dim">
        {thread.replyCount} {thread.replyCount === 1 ? "reply" : "replies"} · started{" "}
        {formatAge(thread.createdAt, now)}
        {thread.files.length > 0 &&
          ` · ${thread.files.length} ${thread.files.length === 1 ? "file" : "files"}`}
      </div>
      {thread.sessions.map((session) => (
        <SessionCard key={session.id} session={session} />
      ))}
    </div>
  );
}

function Threads({
  sections,
  error,
  now,
  onOpen,
}: {
  sections: ProjectThreadSection[] | null;
  error: string | null;
  now: number;
  onOpen: (threadId: string) => void;
}) {
  const shown = (sections ?? []).filter((section) => section.threads.length > 0);
  return (
    <div className="scroller">
      {error && <Problem text={error} />}
      {sections === null && !error && <div className="empty">Loading threads…</div>}
      {sections !== null && shown.length === 0 && (
        <div className="empty">This project has no threads yet.</div>
      )}
      {shown.map((section) => (
        <section key={section.status} className="thread-section">
          <h2>
            {STATUS_LABELS[section.status]} <span className="dim">{section.count}</span>
          </h2>
          {section.threads.map((thread) => (
            <button
              key={thread.id}
              type="button"
              className="thread-row"
              onClick={() => onOpen(thread.id)}
            >
              <ThreadRow thread={thread} now={now} />
            </button>
          ))}
          {section.count > section.threads.length && (
            <div className="dim thread-more">
              {section.count - section.threads.length} more not shown
            </div>
          )}
        </section>
      ))}
    </div>
  );
}

function Thread({
  project,
  threadId,
  tick,
  now,
}: {
  project: ProjectSummary;
  threadId: string;
  tick: number;
  now: number;
}) {
  const thread = useLoad(
    `thread:${project.id}:${threadId}`,
    () => projects().call("thread", { projectId: project.id, threadId }),
    tick,
  );
  return (
    <div className="scroller">
      {thread.error && <Problem text={thread.error} />}
      {thread.data === null && thread.loading && <div className="empty">Loading the thread…</div>}
      {thread.data?.map((message) => (
        <MessageRow
          key={message.id}
          message={message}
          coordinatorSessionId={project.coordinatorSessionId}
          now={now}
          inThread
        />
      ))}
    </div>
  );
}

function Project({ project, tick, now }: { project: ProjectSummary; tick: number; now: number }) {
  const [view, setView] = useState<View>({ kind: "messages" });
  const [back, setBack] = useState<"messages" | "threads">("messages");
  const sections = useLoad(
    `threads:${project.id}`,
    () => projects().call("threads", { projectId: project.id }),
    tick,
  );
  const openThread = useCallback(
    (threadId: string) =>
      setView((current) => {
        if (current.kind !== "thread") setBack(current.kind);
        return { kind: "thread", threadId };
      }),
    [],
  );
  const leaveThread = useCallback(() => setView({ kind: back }), [back]);

  useEffect(() => {
    if (view.kind !== "thread") return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") leaveThread();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [view.kind, leaveThread]);

  const threads = sections.data?.flatMap((section) => section.threads) ?? [];
  const open = view.kind === "thread" ? threads.find((t) => t.id === view.threadId) : undefined;
  const active = (sections.data ?? [])
    .filter((section) => section.status === "needs_input" || section.status === "working")
    .reduce((sum, section) => sum + section.count, 0);

  return (
    <OpenThreadContext.Provider value={openThread}>
      <header className="project-head">
        {view.kind === "thread" ? (
          <>
            <button type="button" className="icon-button" title="Back (Esc)" onClick={leaveThread}>
              <ArrowLeft size={16} />
            </button>
            <span className="project-title">{open ? firstLine(open.body) : "Thread"}</span>
            {open?.threadStatus && <StatusBadge status={open.threadStatus} />}
          </>
        ) : (
          <>
            <span className="project-title">{project.name}</span>
            <div className="tabs">
              <button
                type="button"
                className={view.kind === "messages" ? "tab tab-on" : "tab"}
                onClick={() => setView({ kind: "messages" })}
              >
                Messages
              </button>
              <button
                type="button"
                className={view.kind === "threads" ? "tab tab-on" : "tab"}
                onClick={() => setView({ kind: "threads" })}
              >
                Threads{active > 0 && <span className="tab-count">{active}</span>}
              </button>
            </div>
          </>
        )}
      </header>
      {view.kind === "messages" && <Messages project={project} tick={tick} now={now} />}
      {view.kind === "threads" && (
        <Threads sections={sections.data} error={sections.error} now={now} onOpen={openThread} />
      )}
      {view.kind === "thread" && (
        <Thread project={project} threadId={view.threadId} tick={tick} now={now} />
      )}
    </OpenThreadContext.Provider>
  );
}

export function App() {
  const [tick, setTick] = useState(0);
  const [now, setNow] = useState(() => Date.now());
  const [selected, setSelected] = useState<string | null>(null);
  const list = useLoad("projects", () => projects().call("list", {}), tick);
  const refresh = useCallback(() => {
    setTick((value) => value + 1);
    setNow(Date.now());
  }, []);

  useEffect(() => {
    const timer = window.setInterval(() => {
      if (document.visibilityState === "visible") refresh();
    }, REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [refresh]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.ctrlKey && event.key === "q") projects().quit();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const all = list.data ?? [];
  const project = all.find((candidate) => candidate.id === selected) ?? all[0] ?? null;

  return (
    <div className="app">
      <nav className="sidebar">
        <div className="sidebar-head">
          <span>Projects</span>
          <button
            type="button"
            className={list.loading ? "icon-button spinning" : "icon-button"}
            title="Refresh"
            onClick={refresh}
          >
            <RefreshCw size={14} />
          </button>
        </div>
        {all.map((candidate) => (
          <button
            key={candidate.id}
            type="button"
            className={candidate.id === project?.id ? "project project-on" : "project"}
            onClick={() => setSelected(candidate.id)}
          >
            <span className="project-name">
              {candidate.hasUnread && <span className="unread-dot" title="Unread" />}
              {candidate.name}
            </span>
            <span className="dim project-age">
              {candidate.closed
                ? "closed"
                : candidate.lastActivityAt
                  ? formatAge(candidate.lastActivityAt, now)
                  : ""}
            </span>
          </button>
        ))}
        <div className="sidebar-note dim">Experimental and read-only.</div>
      </nav>
      <main className="main">
        {list.error && <Problem text={list.error} />}
        {list.data === null && list.loading && <div className="empty">Loading your projects…</div>}
        {list.data !== null && all.length === 0 && (
          <div className="empty">You have no Claude Code Projects yet.</div>
        )}
        {project && <Project key={project.id} project={project} tick={tick} now={now} />}
      </main>
    </div>
  );
}
