import { PanelRight, RefreshCw, Settings2 } from "lucide-react";
import { useCallback, useEffect, useMemo, useState, useSyncExternalStore } from "react";
import type { ProjectFile, ProjectSummary } from "../shared/projects";
import { loadProjectIconFont, ProjectLogo, projectColor } from "../ui/components/ProjectLogo";
import { Problem, ProjectChat } from "./Conversation";
import { type ProjectView, ProjectViewContext } from "./context";
import { Dashboard, type DashboardTab } from "./Dashboard";
import { projects, useLoad, usePaneFocused, useProject } from "./data";
import { Overlay, type OverlayTarget } from "./Overlay";
import { ThreadPane } from "./ThreadPane";
import { threadSection } from "./threads";

const LIST_REFRESH_MS = 60_000;
const WIDE = "(min-width: 600px)";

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
}: {
  project: ProjectSummary;
  refresh: number;
  now: number;
  focused: boolean;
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
    ? data.threads.filter(
        (thread) =>
          thread.isThread && thread.notice === null && threadSection(thread, now) === "needs",
      ).length
    : project.waitingCount;

  const newestId = data.chat.at(-1)?.id ?? null;
  const { markRead } = data.actions;
  useEffect(() => {
    if (focused && project.hasUnread && newestId !== null) markRead(null, newestId, false);
  }, [focused, project.hasUnread, newestId, markRead]);

  const busy =
    Object.values(data.working).some(Boolean) ||
    data.threads.some((thread) => thread.isThread && threadSection(thread, now) === "running");
  const projectName = project.name;
  useEffect(() => {
    projects().report(
      waiting > 0
        ? {
            state: "blocked",
            message: `${waiting} ${waiting === 1 ? "thread" : "threads"} waiting on you in ${projectName}`,
          }
        : busy
          ? { state: "working", message: `Working in ${projectName}` }
          : { state: "idle", message: null },
    );
  }, [waiting, busy, projectName]);

  const showChat = wide || pane.kind === "closed";
  const threadsLabel =
    waiting > 0 ? `${waiting} ${waiting === 1 ? "thread" : "threads"} waiting on you` : "Threads";
  return (
    <ProjectViewContext.Provider value={view}>
      <header className="project-head">
        <ProjectLogo icon={project.icon} color={project.color} size={24} />
        <div className="project-names">
          <span className="project-title">{project.name}</span>
          {project.topic && <span className="project-topic">{project.topic}</span>}
        </div>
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
          title="Project settings"
          onClick={() => setOverlay({ kind: "settings" })}
        >
          <Settings2 size={16} />
        </button>
        <button
          type="button"
          className={pane.kind === "closed" ? "icon-button" : "icon-button icon-button-on"}
          title={threadsLabel}
          onClick={() =>
            setPane(pane.kind === "closed" ? { kind: "dashboard" } : { kind: "closed" })
          }
        >
          <PanelRight size={16} />
          {waiting > 0 && <span className="pip">{waiting}</span>}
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
  const list = useLoad("projects", () => projects().call("list", {}), refresh);
  const reload = useCallback(() => {
    setRefresh((value) => value + 1);
    setNow(Date.now());
  }, []);

  useEffect(() => {
    projects()
      .start()
      .then((start) => {
        loadProjectIconFont(start.iconFont);
        setSelected((current) => current ?? start.projectId);
      });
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
  const project = all.find((candidate) => candidate.id === selected) ?? open[0] ?? all[0] ?? null;
  const accent = project?.color ? projectColor(project.color) : null;
  useEffect(() => {
    const { style } = document.documentElement;
    if (accent === null) style.removeProperty("--accent");
    else style.setProperty("--accent", accent);
  }, [accent]);

  return (
    <div className="app">
      <nav className="rail" aria-label="Projects">
        {[...open, ...all.filter((candidate) => candidate.closed)].map((candidate) => (
          <button
            key={candidate.id}
            type="button"
            className={[
              "rail-item",
              candidate.id === project?.id ? "rail-item-on" : "",
              candidate.closed ? "rail-item-closed" : "",
            ].join(" ")}
            title={
              candidate.waitingCount > 0
                ? `${candidate.name}: ${candidate.waitingCount} waiting on you`
                : candidate.closed
                  ? `${candidate.name} (archived)`
                  : candidate.name
            }
            onClick={() => setSelected(candidate.id)}
          >
            <ProjectLogo icon={candidate.icon} color={candidate.color} size={30} />
            {candidate.waitingCount > 0 ? (
              <span className="pip">{candidate.waitingCount}</span>
            ) : (
              candidate.hasUnread && <span className="pip pip-dot" />
            )}
          </button>
        ))}
        <span className="spacer" />
        <button
          type="button"
          className={list.loading ? "icon-button spinning" : "icon-button"}
          title="Refresh"
          onClick={reload}
        >
          <RefreshCw size={15} />
        </button>
      </nav>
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
          />
        )}
      </main>
    </div>
  );
}
