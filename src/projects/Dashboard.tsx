import { ChevronDown, ChevronRight, FileText, Folder, GitPullRequest, Search } from "lucide-react";
import { useMemo, useState } from "react";
import type { ProjectMessage, ProjectPullRequest } from "../shared/projects";
import { formatAge } from "../ui/format";
import { Problem } from "./Conversation";
import { useProjectView } from "./context";
import { projects, useLoad } from "./data";
import { StatusIcon } from "./Message";
import { ThreadMenu } from "./ThreadPane";
import {
  groupThreads,
  MORE_ROWS,
  type ThreadGroup,
  type ThreadSectionId,
  threadActivityAt,
  threadSummary,
  threadTitle,
} from "./threads";

export const DASHBOARD_TABS = [
  { id: "threads", label: "Threads" },
  { id: "library", label: "Library" },
  { id: "prs", label: "Pull requests" },
  { id: "routines", label: "Scheduled tasks" },
] as const;
export type DashboardTab = (typeof DASHBOARD_TABS)[number]["id"];

function PullRequestChip({ pullRequest }: { pullRequest: ProjectPullRequest }) {
  return (
    <span className="chip" title={pullRequest.title}>
      <GitPullRequest size={12} />#{pullRequest.number}
      <span className="dim">{pullRequest.state}</span>
    </span>
  );
}

function ThreadRow({
  thread,
  section,
  pullRequests,
}: {
  thread: ProjectMessage;
  section: ThreadSectionId;
  pullRequests: ProjectPullRequest[];
}) {
  const { openThread, now } = useProjectView();
  return (
    <div className={section === "done" ? "thread-row thread-row-done" : "thread-row"}>
      <button type="button" className="thread-row-main" onClick={() => openThread(thread.id)}>
        <span className="thread-row-title">
          <StatusIcon section={section} />
          <span>{threadTitle(thread)}</span>
        </span>
        <span className="thread-row-summary dim">{threadSummary(thread, section)}</span>
        {pullRequests.length > 0 && (
          <span className="chips">
            {pullRequests.map((pullRequest) => (
              <PullRequestChip key={pullRequest.url} pullRequest={pullRequest} />
            ))}
          </span>
        )}
      </button>
      <span className="thread-row-side">
        {thread.hasUnread ? (
          <span className="unread-dot" title="Unread" />
        ) : (
          <span className="dim thread-row-time">
            {formatAge(new Date(threadActivityAt(thread)).toISOString(), now)}
          </span>
        )}
        <ThreadMenu thread={thread} />
      </span>
    </div>
  );
}

function Section({
  group,
  pullRequestsByThread,
}: {
  group: ThreadGroup;
  pullRequestsByThread: Map<string, ProjectPullRequest[]>;
}) {
  const [collapsed, setCollapsed] = useState(false);
  const [shown, setShown] = useState<number>(group.firstRows);
  const visible = group.threads.slice(0, shown);
  return (
    <section className="section">
      <button type="button" className="section-head" onClick={() => setCollapsed((v) => !v)}>
        {collapsed ? <ChevronRight size={14} /> : <ChevronDown size={14} />}
        {group.heading}
        <span className="dim">{group.threads.length}</span>
      </button>
      {!collapsed &&
        visible.map((thread) => (
          <ThreadRow
            key={thread.id}
            thread={thread}
            section={group.id}
            pullRequests={pullRequestsByThread.get(thread.id) ?? []}
          />
        ))}
      {!collapsed && group.threads.length > group.firstRows && (
        <button
          type="button"
          className="link section-more"
          onClick={() =>
            setShown((count) =>
              count >= group.threads.length ? group.firstRows : count + MORE_ROWS,
            )
          }
        >
          {shown >= group.threads.length ? "Show less" : "Show more"}
        </button>
      )}
    </section>
  );
}

function ThreadsTab({ pullRequests }: { pullRequests: ProjectPullRequest[] }) {
  const { data, now } = useProjectView();
  const [query, setQuery] = useState("");
  const groups = useMemo(() => groupThreads(data.threads, now, query), [data.threads, now, query]);
  const pullRequestsByThread = useMemo(() => {
    const byThread = new Map<string, ProjectPullRequest[]>();
    for (const pullRequest of pullRequests) {
      if (pullRequest.threadId === null) continue;
      byThread.set(pullRequest.threadId, [
        ...(byThread.get(pullRequest.threadId) ?? []),
        pullRequest,
      ]);
    }
    return byThread;
  }, [pullRequests]);
  const working = groups.some((group) => group.id !== "done");

  return (
    <div className="scroller">
      <label className="search">
        <Search size={14} />
        <input
          type="search"
          placeholder="Search threads"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
        />
      </label>
      {data.threadsError && <Problem text="Couldn’t load threads right now." />}
      {!data.threadsLoaded && !data.threadsError && <div className="empty">Loading…</div>}
      {data.threadsLoaded && data.threads.length === 0 && (
        <div className="empty">No threads yet. Ask for some work and it will show up here.</div>
      )}
      {data.threadsLoaded && data.threads.length > 0 && groups.length === 0 && (
        <div className="empty">No threads match your search.</div>
      )}
      {data.threadsLoaded && query === "" && groups.length > 0 && !working && (
        <div className="empty">All caught up</div>
      )}
      {groups.map((group) => (
        <Section key={group.id} group={group} pullRequestsByThread={pullRequestsByThread} />
      ))}
      {data.threadsTruncated && <div className="empty">Older threads aren’t shown.</div>}
    </div>
  );
}

const formatSize = (bytes: number) =>
  bytes >= 1_000_000
    ? `${(bytes / 1_000_000).toFixed(1)} MB`
    : `${Math.max(1, Math.round(bytes / 1000))} kB`;

function LibraryTab({
  refresh,
  onOpenFile,
}: {
  refresh: number;
  onOpenFile: (path: string) => void;
}) {
  const { project, now, openThread } = useProjectView();
  const projectId = project.id;
  const artifacts = useLoad(
    `artifacts:${projectId}`,
    () => projects().call("artifacts", { projectId }),
    refresh,
  );
  const files = useLoad(
    `files:${projectId}`,
    () => projects().call("files", { projectId }),
    refresh,
  );
  const entries = useMemo(
    () => [...(files.data?.entries ?? [])].sort((a, b) => a.path.localeCompare(b.path)),
    [files.data],
  );
  return (
    <div className="scroller">
      <section className="section">
        <div className="section-head">Artifacts</div>
        {artifacts.error && <Problem text={artifacts.error} />}
        {artifacts.data?.length === 0 && <div className="empty">No artifacts yet</div>}
        {artifacts.data?.map((artifact) => {
          const threadId = artifact.threadIds[0];
          return (
            <div key={artifact.id} className="list-row">
              <button
                type="button"
                className="list-row-main"
                title={`${artifact.url} (click to copy)`}
                onClick={() => projects().copy(artifact.url)}
              >
                <FileText size={14} />
                <span className="list-row-title">{artifact.title}</span>
              </button>
              {artifact.updatedAt && (
                <span className="dim list-row-meta">{formatAge(artifact.updatedAt, now)}</span>
              )}
              {threadId && (
                <button type="button" className="link" onClick={() => openThread(threadId)}>
                  View thread
                </button>
              )}
            </div>
          );
        })}
      </section>
      <section className="section">
        <div className="section-head">Files</div>
        {files.error && <Problem text={files.error} />}
        {files.data && entries.length === 0 && <div className="empty">No files yet</div>}
        {entries.map((entry) => {
          const depth = entry.path.split("/").length - 1;
          const name = entry.path.split("/").at(-1) ?? entry.path;
          return entry.isDirectory ? (
            <div
              key={entry.path}
              className="list-row file-row"
              style={{ paddingLeft: `${depth}rem` }}
            >
              <span className="list-row-main">
                <Folder size={14} />
                <span className="list-row-title">{name}</span>
              </span>
            </div>
          ) : (
            <div
              key={entry.path}
              className="list-row file-row"
              style={{ paddingLeft: `${depth}rem` }}
            >
              <button
                type="button"
                className="list-row-main"
                title={entry.path}
                onClick={() => onOpenFile(entry.path)}
              >
                <FileText size={14} />
                <span className="list-row-title">{name}</span>
              </button>
              {entry.sizeBytes !== null && (
                <span className="dim list-row-meta">{formatSize(entry.sizeBytes)}</span>
              )}
            </div>
          );
        })}
        {files.data?.truncated && <div className="empty">More files aren’t shown.</div>}
      </section>
    </div>
  );
}

function PullRequestsTab({
  pullRequests,
  error,
}: {
  pullRequests: ProjectPullRequest[] | null;
  error: string | null;
}) {
  const { now, openThread, threadsById } = useProjectView();
  return (
    <div className="scroller">
      {error && <Problem text={error} />}
      {pullRequests?.length === 0 && (
        <div className="empty">
          No pull requests yet. Pull requests come from the thread that made the changes.
        </div>
      )}
      {pullRequests?.map((pullRequest) => {
        const { threadId } = pullRequest;
        const thread = threadId === null ? undefined : threadsById.get(threadId);
        return (
          <div key={pullRequest.url} className="list-row list-row-stacked">
            <button
              type="button"
              className="list-row-main"
              title={`${pullRequest.url} (click to copy)`}
              onClick={() => projects().copy(pullRequest.url)}
            >
              <GitPullRequest size={14} />
              <span className="list-row-text">
                <span className="list-row-title">{pullRequest.title}</span>
                <span className="dim">
                  {pullRequest.repository}#{pullRequest.number} · {pullRequest.state}
                  {pullRequest.additions !== null && pullRequest.deletions !== null && (
                    <>
                      {" · "}
                      <span className="added">+{pullRequest.additions}</span>{" "}
                      <span className="removed">−{pullRequest.deletions}</span>
                    </>
                  )}
                  {pullRequest.updatedAt && ` · ${formatAge(pullRequest.updatedAt, now)}`}
                </span>
              </span>
            </button>
            {threadId && (
              <button
                type="button"
                className="link list-row-sub"
                onClick={() => openThread(threadId)}
              >
                {thread ? threadTitle(thread) : "View thread"}
              </button>
            )}
          </div>
        );
      })}
    </div>
  );
}

function RoutinesTab({ refresh }: { refresh: number }) {
  const { project, now } = useProjectView();
  const projectId = project.id;
  const routines = useLoad(
    `routines:${projectId}`,
    () => projects().call("routines", { projectId }),
    refresh,
  );
  return (
    <div className="scroller">
      {routines.error && <Problem text={routines.error} />}
      {routines.data?.length === 0 && (
        <div className="empty">
          No scheduled tasks yet. Ask Claude in the project chat to set one up.
        </div>
      )}
      {routines.data?.map((routine) => (
        <div key={routine.id} className="list-row list-row-tall">
          <span className="list-row-main">
            <span className="list-row-text">
              <span className="list-row-title">{routine.name}</span>
              <span className="dim">
                {routine.schedule}
                {routine.nextRunAt &&
                  ` · next ${new Date(routine.nextRunAt).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })}`}
                {routine.lastRunAt && ` · last ran ${formatAge(routine.lastRunAt, now)}`}
              </span>
            </span>
          </span>
          <span className={routine.enabled ? "badge badge-running" : "badge"}>
            {routine.enabled ? "On" : "Paused"}
          </span>
        </div>
      ))}
    </div>
  );
}

export function Dashboard({
  tab,
  onTab,
  refresh,
  waiting,
  onOpenFile,
}: {
  tab: DashboardTab;
  onTab: (tab: DashboardTab) => void;
  refresh: number;
  waiting: number;
  onOpenFile: (path: string) => void;
}) {
  const { project } = useProjectView();
  const projectId = project.id;
  const pullRequests = useLoad(
    `prs:${projectId}`,
    () => projects().call("pullRequests", { projectId }),
    refresh,
  );
  return (
    <>
      <header className="pane-head pane-tabs">
        {DASHBOARD_TABS.map((item) => (
          <button
            key={item.id}
            type="button"
            className={item.id === tab ? "tab tab-on" : "tab"}
            onClick={() => onTab(item.id)}
          >
            {item.label}
            {item.id === "threads" && waiting > 0 && (
              <span
                className="tab-count"
                title={`${waiting} ${waiting === 1 ? "thread" : "threads"} waiting on you`}
              >
                {waiting}
              </span>
            )}
          </button>
        ))}
      </header>
      {tab === "threads" && <ThreadsTab pullRequests={pullRequests.data ?? []} />}
      {tab === "library" && <LibraryTab refresh={refresh} onOpenFile={onOpenFile} />}
      {tab === "prs" && (
        <PullRequestsTab pullRequests={pullRequests.data} error={pullRequests.error} />
      )}
      {tab === "routines" && <RoutinesTab refresh={refresh} />}
    </>
  );
}
