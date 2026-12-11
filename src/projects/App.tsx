import { PanelLeft, PanelRight, RefreshCw, Settings } from "lucide-react";
import { useCallback, useEffect, useMemo, useState, useSyncExternalStore } from "react";
import type { ProjectFile, ProjectSummary } from "../shared/projects";
import { formatAge } from "../ui/format";
import { Problem, ProjectChat } from "./Conversation";
import { type ProjectView, ProjectViewContext } from "./context";
import { Dashboard, type DashboardTab } from "./Dashboard";
import { projects, useLoad, usePaneFocused, useProject } from "./data";
import { Overlay, type OverlayTarget } from "./Overlay";
import { ThreadPane } from "./ThreadPane";
import { threadSection } from "./threads";

const LIST_REFRESH_MS = 60_000;
const WIDE = "(min-width: 600px)";

const ROOMY = "(min-width: 900px)";

function useMedia(media: string) {
  return useSyncExternalStore(
    (notify) => {
      const query = window.matchMedia(media);
      query.addEventListener("change", notify);
      return () => query.removeEventListener("change", notify);
    },
    () => window.matchMedia(media).matches,
  );
}

type Pane = { kind: "closed" } | { kind: "dashboard" } | { kind: "thread"; threadId: string };

function Project({
  project,
  refresh,
  now,
  focused,
  onSidebar,
}: {
  project: ProjectSummary;
  refresh: number;
  now: number;
  focused: boolean;
  onSidebar: (() => void) | null;
}) {
  const wide = useMedia(WIDE);
  const [pane, setPane] = useState<Pane>(() =>
    window.matchMedia(WIDE).matches ? { kind: "dashboard" } : { kind: "closed" },
  );
  const [tab, setTab] = useState<DashboardTab>("threads");
  const [overlay, setOverlay] = useState<OverlayTarget | null>(null);
  const openThreadId = pane.kind === "thread" ? pane.threadId : null;
  const data = useProject(project, refresh, openThreadId);

  const openThread = useCallback((threadId: string) => setPane({ kind: "thread", threadId }), []);
  const openOutput = useCallback(
    (file: ProjectFile) => setOverlay({ kind: "output", id: file.id, filename: file.filename }),
    [],
  );
  const closeThread = useCallback(() => setPane({ kind: "dashboard" }), []);
  const closeOverlay = useCallback(() => setOverlay(null), []);
  const threadsById = useMemo(
    () => new Map(data.threads.map((thread) => [thread.id, thread])),
    [data.threads],
  );
  const view = useMemo<ProjectView>(
    () => ({ project, data, threadsById, now, focused, openThread, openOutput }),
    [project, data, threadsById, now, focused, openThread, openOutput],
  );
  const waiting = data.threadsLoaded
    ? data.threads.filter((thread) => thread.isThread && threadSection(thread, now) === "needs")
        .length
    : project.waitingCount;

  const newestId = data.chat.at(-1)?.id ?? null;
  const { markRead } = data.actions;
  useEffect(() => {
    if (focused && project.hasUnread && newestId !== null) {
      markRead(null, newestId, false);
    }
  }, [focused, project.hasUnread, newestId, markRead]);

  const showChat = wide || pane.kind === "closed";
  return (
    <ProjectViewContext.Provider value={view}>
      <header className="project-head">
        {onSidebar && (
          <button type="button" className="icon-button" title="Projects" onClick={onSidebar}>
            <PanelLeft size={15} />
          </button>
        )}
        <span className="project-title">{project.name}</span>
        {project.topic && <span className="project-topic dim">{project.topic}</span>}
        <span className="spacer" />
        <span
          className={data.live ? "live live-on" : "live"}
          title={
            data.live
              ? "Live: new messages appear as they are sent"
              : "Not live: checking for new messages every minute"
          }
        />
        <button
          type="button"
          className="icon-button"
          title="Settings"
          onClick={() => setOverlay({ kind: "settings" })}
        >
          <Settings size={15} />
        </button>
        <button
          type="button"
          className={pane.kind === "closed" ? "toggle" : "toggle toggle-on"}
          title={
            waiting > 0
              ? `${waiting} ${waiting === 1 ? "thread" : "threads"} waiting on you`
              : "Threads"
          }
          onClick={() =>
            setPane(pane.kind === "closed" ? { kind: "dashboard" } : { kind: "closed" })
          }
        >
          <PanelRight size={15} />
          Threads
          {waiting > 0 && <span className="tab-count">{waiting}</span>}
        </button>
      </header>
      <div className="panes">
        {showChat && (
          <section className="pane pane-chat">
            <ProjectChat />
          </section>
        )}
        {pane.kind !== "closed" && (
          <section className="pane pane-side">
            {pane.kind === "thread" ? (
              <ThreadPane key={pane.threadId} threadId={pane.threadId} onClose={closeThread} />
            ) : (
              <Dashboard
                tab={tab}
                onTab={setTab}
                refresh={refresh}
                waiting={waiting}
                onOpenFile={(path) => setOverlay({ kind: "file", path })}
              />
            )}
          </section>
        )}
      </div>
      {overlay && <Overlay target={overlay} onClose={closeOverlay} />}
    </ProjectViewContext.Provider>
  );
}

export function App() {
  const [refresh, setRefresh] = useState(0);
  const [now, setNow] = useState(() => Date.now());
  const [selected, setSelected] = useState<string | null>(null);
  const focused = usePaneFocused();
  const roomy = useMedia(ROOMY);
  const [sidebarOpen, setSidebarOpen] = useState(false);
  const list = useLoad("projects", () => projects().call("list", {}), refresh);
  const reload = useCallback(() => {
    setRefresh((value) => value + 1);
    setNow(Date.now());
  }, []);

  useEffect(() => {
    const timer = window.setInterval(() => {
      if (document.visibilityState === "visible") reload();
    }, LIST_REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [reload]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.ctrlKey && event.key === "q") projects().quit();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const all = list.data ?? [];
  const open = all.filter((candidate) => !candidate.closed);
  const closed = all.filter((candidate) => candidate.closed);
  const project = all.find((candidate) => candidate.id === selected) ?? open[0] ?? all[0] ?? null;

  const row = (candidate: ProjectSummary) => (
    <button
      key={candidate.id}
      type="button"
      className={candidate.id === project?.id ? "project project-on" : "project"}
      title={`Open project ${candidate.name}`}
      onClick={() => {
        setSelected(candidate.id);
        setSidebarOpen(false);
      }}
    >
      <span className="project-name">
        {candidate.hasUnread && <span className="unread-dot" title="Unread" />}
        <span>{candidate.name}</span>
      </span>
      {candidate.waitingCount > 0 ? (
        <span
          className="tab-count"
          title={`${candidate.waitingCount} ${candidate.waitingCount === 1 ? "thread" : "threads"} waiting on you`}
        >
          {candidate.waitingCount}
        </span>
      ) : (
        <span className="dim project-age">
          {candidate.lastActivityAt ? formatAge(candidate.lastActivityAt, now) : ""}
        </span>
      )}
    </button>
  );

  return (
    <div className="app">
      {(roomy || sidebarOpen || project === null) && (
        <nav className={roomy ? "sidebar" : "sidebar sidebar-over"}>
          <div className="sidebar-head">
            <span>Projects</span>
            <button
              type="button"
              className={list.loading ? "icon-button spinning" : "icon-button"}
              title="Refresh"
              onClick={reload}
            >
              <RefreshCw size={14} />
            </button>
          </div>
          {open.map(row)}
          {closed.length > 0 && <div className="sidebar-label">Archived</div>}
          {closed.map(row)}
          <div className="sidebar-note dim">Experimental. Uses an undocumented API.</div>
        </nav>
      )}
      <main className="main">
        {list.error && <Problem text={list.error} />}
        {list.data === null && list.loading && <div className="empty">Loading your projects…</div>}
        {list.data !== null && all.length === 0 && (
          <div className="empty">You have no Claude Code Projects yet.</div>
        )}
        {project && (
          <Project
            key={project.id}
            project={project}
            refresh={refresh}
            now={now}
            focused={focused}
            onSidebar={roomy ? null : () => setSidebarOpen((value) => !value)}
          />
        )}
      </main>
    </div>
  );
}
