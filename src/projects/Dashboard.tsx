import {
  CalendarClock,
  ChevronDown,
  ChevronRight,
  Folder,
  GitMerge,
  GitPullRequest,
  GitPullRequestClosed,
  GitPullRequestDraft,
  Inbox,
  LibraryBig,
  type LucideIcon,
  MessageSquare,
  MessagesSquare,
  Pause,
  Play,
  Search,
  Sparkles,
} from "lucide-react";
import { useMemo, useState } from "react";
import type { ProjectMessage, ProjectPullRequest } from "../shared/projects";
import { formatAge } from "../ui/format";
import { Problem } from "./Conversation";
import { useProjectView } from "./context";
import { projects, useLoad } from "./data";
import { FileIcon, formatSize, StatusIcon } from "./Message";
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
  { id: "threads", label: "Threads", icon: MessagesSquare },
  { id: "library", label: "Library", icon: LibraryBig },
  { id: "prs", label: "Pull requests", icon: GitPullRequest },
  { id: "routines", label: "Scheduled tasks", icon: CalendarClock },
] as const;
export type DashboardTab = (typeof DASHBOARD_TABS)[number]["id"];

function Empty({ icon: Icon, text }: { icon: LucideIcon; text: string }) {
  return (
    <div className="empty empty-tall">
      <Icon size={22} />
      <span>{text}</span>
    </div>
  );
}

const PR_ICONS = new Map<string, LucideIcon>([
  ["open", GitPullRequest],
  ["draft", GitPullRequestDraft],
  ["merged", GitMerge],
  ["closed", GitPullRequestClosed],
]);

function PullRequestIcon({ state, size }: { state: string; size: number }) {
  const Icon = PR_ICONS.get(state) ?? GitPullRequest;
  return (
    <span className={`pr pr-${state}`} title={state}>
      <Icon size={size} />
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
        <StatusIcon section={section} />
        <span className="thread-row-text">
          <span className="thread-row-title">{threadTitle(thread)}</span>
          <span className="thread-row-summary">{threadSummary(thread, section)}</span>
          {(pullRequests.length > 0 || thread.replyCount > 0 || thread.files.length > 0) && (
            <span className="thread-row-meta">
              {thread.replyCount > 0 && (
                <span className="count" title={`${thread.replyCount} replies`}>
                  <MessageSquare size={12} />
                  {thread.replyCount}
                </span>
              )}
              {thread.files.length > 0 && (
                <span className="count" title={`${thread.files.length} files`}>
                  <FileIcon name="" size={12} />
                  {thread.files.length}
                </span>
              )}
              {pullRequests.map((pullRequest) => (
                <span
                  key={pullRequest.url}
                  className="count"
                  title={`${pullRequest.title} (${pullRequest.state})`}
                >
                  <PullRequestIcon state={pullRequest.state} size={12} />
                  {pullRequest.number}
                </span>
              ))}
            </span>
          )}
        </span>
      </button>
      <span className="thread-row-side">
        {thread.hasUnread ? (
          <span className="unread-dot" title="Unread" />
        ) : (
          <time>{formatAge(new Date(threadActivityAt(thread)).toISOString(), now)}</time>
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
  const all = shown >= group.threads.length;
  return (
    <section className="section">
      <button type="button" className="section-head" onClick={() => setCollapsed((v) => !v)}>
        {collapsed ? <ChevronRight size={14} /> : <ChevronDown size={14} />}
        <span>{group.heading}</span>
        <span className="section-count">{group.threads.length}</span>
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
          className="section-more"
          onClick={() => setShown((count) => (all ? group.firstRows : count + MORE_ROWS))}
        >
          {all ? <ChevronDown size={13} className="flip" /> : <ChevronDown size={13} />}
          {all ? "Show less" : "Show more"}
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
        <Empty icon={Inbox} text="No threads yet. Ask for some work and it will show up here." />
      )}
      {data.threadsLoaded && data.threads.length > 0 && groups.length === 0 && (
        <Empty icon={Search} text="No threads match your search." />
      )}
      {groups.map((group) => (
        <Section key={group.id} group={group} pullRequestsByThread={pullRequestsByThread} />
      ))}
      {data.threadsTruncated && <div className="empty">Older threads aren’t shown.</div>}
    </div>
  );
}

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
  const nothing = artifacts.data?.length === 0 && files.data !== null && entries.length === 0;
  return (
    <div className="scroller">
      {artifacts.error && <Problem text={artifacts.error} />}
      {files.error && <Problem text={files.error} />}
      {nothing && (
        <Empty
          icon={LibraryBig}
          text="Nothing here yet. Files and artifacts Claude makes land here."
        />
      )}
      {(artifacts.data?.length ?? 0) > 0 && (
        <section className="section">
          <div className="section-head">
            <Sparkles size={14} />
            <span>Artifacts</span>
            <span className="section-count">{artifacts.data?.length}</span>
          </div>
          {artifacts.data?.map((artifact) => {
            const threadId = artifact.threadIds[0];
            return (
              <div key={artifact.id} className="list-row">
                <button
                  type="button"
                  className="list-row-main"
                  title="Open the artifact"
                  onClick={() => projects().open(artifact.url)}
                >
                  <FileIcon name=".md" />
                  <span className="list-row-title">{artifact.title}</span>
                </button>
                {artifact.updatedAt && <time>{formatAge(artifact.updatedAt, now)}</time>}
                {threadId && (
                  <button
                    type="button"
                    className="icon-button icon-button-small"
                    title="View thread"
                    onClick={() => openThread(threadId)}
                  >
                    <ChevronRight size={14} />
                  </button>
                )}
              </div>
            );
          })}
        </section>
      )}
      {entries.length > 0 && (
        <section className="section">
          <div className="section-head">
            <Folder size={14} />
            <span>Files</span>
            <span className="section-count">
              {entries.filter((entry) => !entry.isDirectory).length}
            </span>
          </div>
          {entries.map((entry) => {
            const depth = entry.path.split("/").length - 1;
            const name = entry.path.split("/").at(-1) ?? entry.path;
            const indent = { paddingLeft: `${0.5 + depth * 1.1}rem` };
            return entry.isDirectory ? (
              <div key={entry.path} className="list-row list-row-folder" style={indent}>
                <span className="list-row-main">
                  <Folder size={14} />
                  <span className="list-row-title">{name}</span>
                </span>
              </div>
            ) : (
              <div key={entry.path} className="list-row" style={indent}>
                <button
                  type="button"
                  className="list-row-main"
                  title={`Preview ${entry.path}`}
                  onClick={() => onOpenFile(entry.path)}
                >
                  <FileIcon name={name} />
                  <span className="list-row-title">{name}</span>
                </button>
                {entry.sizeBytes !== null && <time>{formatSize(entry.sizeBytes)}</time>}
              </div>
            );
          })}
          {files.data?.truncated && <div className="empty">More files aren’t shown.</div>}
        </section>
      )}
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
  const { now, openThread } = useProjectView();
  return (
    <div className="scroller">
      {error && <Problem text={error} />}
      {pullRequests?.length === 0 && (
        <Empty
          icon={GitPullRequest}
          text="No pull requests yet. They come from the thread that made the changes."
        />
      )}
      {pullRequests?.map((pullRequest) => {
        const { threadId } = pullRequest;
        return (
          <div key={pullRequest.url} className="list-row list-row-tall">
            <button
              type="button"
              className="list-row-main"
              title="Open the pull request"
              onClick={() => projects().open(pullRequest.url)}
            >
              <PullRequestIcon state={pullRequest.state} size={15} />
              <span className="list-row-text">
                <span className="list-row-title">{pullRequest.title}</span>
                <span className="list-row-meta">
                  <span className="mono">
                    {pullRequest.repository.split("/").at(-1)}#{pullRequest.number}
                  </span>
                  {pullRequest.additions !== null && pullRequest.deletions !== null && (
                    <span className="mono">
                      <span className="added">+{pullRequest.additions}</span>{" "}
                      <span className="removed">−{pullRequest.deletions}</span>
                    </span>
                  )}
                  {pullRequest.updatedAt && <time>{formatAge(pullRequest.updatedAt, now)}</time>}
                </span>
              </span>
            </button>
            {threadId && (
              <button
                type="button"
                className="icon-button icon-button-small"
                title="View thread"
                onClick={() => openThread(threadId)}
              >
                <MessagesSquare size={14} />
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
        <Empty
          icon={CalendarClock}
          text="No scheduled tasks yet. Ask Claude in the project chat to set one up."
        />
      )}
      {routines.data?.map((routine) => (
        <div key={routine.id} className="list-row list-row-tall">
          <span className="list-row-main">
            <span
              className={routine.enabled ? "status status-running" : "status status-idle"}
              title={routine.enabled ? "On" : "Paused"}
            >
              {routine.enabled ? <Play size={14} /> : <Pause size={14} />}
            </span>
            <span className="list-row-text">
              <span className="list-row-title">{routine.name}</span>
              <span className="list-row-meta">
                <span className="mono">{routine.schedule}</span>
                {routine.nextRunAt && (
                  <span>
                    next{" "}
                    {new Date(routine.nextRunAt).toLocaleString(undefined, {
                      dateStyle: "medium",
                      timeStyle: "short",
                    })}
                  </span>
                )}
                {routine.lastRunAt && <time>ran {formatAge(routine.lastRunAt, now)}</time>}
              </span>
            </span>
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
        {DASHBOARD_TABS.map(({ id, label, icon: Icon }) => (
          <button
            key={id}
            type="button"
            className={id === tab ? "tab tab-on" : "tab"}
            title={label}
            onClick={() => onTab(id)}
          >
            <Icon size={16} />
            {id === tab && <span>{label}</span>}
            {id === "threads" && waiting > 0 && <span className="pip">{waiting}</span>}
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
