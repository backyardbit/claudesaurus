import { FileText, MessagesSquare } from "lucide-react";
import { type ComponentProps, createContext, memo, useContext } from "react";
import ReactMarkdown from "react-markdown";
import rehypeSanitize from "rehype-sanitize";
import remarkGfm from "remark-gfm";
import type {
  ProjectMessage,
  ProjectNotice,
  ProjectSession,
  ProjectThreadStatus,
} from "../shared/projects";
import { formatAge } from "../ui/format";
import { projects } from "./data";

export const OpenThreadContext = createContext<(threadId: string) => void>(() => {});

const THREAD_LINK = /^#(cmsg_[A-Za-z0-9_-]+)$/;
export const STATUS_LABELS = {
  needs_input: "Needs you",
  failed: "Failed",
  working: "Working",
  idle: "Idle",
  resolved: "Resolved",
  archived: "Archived",
} satisfies Record<ProjectThreadStatus, string>;

function Anchor({ href, children }: ComponentProps<"a">) {
  const openThread = useContext(OpenThreadContext);
  const threadId = href?.match(THREAD_LINK)?.[1];
  return (
    <a
      href={href}
      title={threadId ? "Open the thread" : href ? `${href} (click to copy)` : undefined}
      onClick={(event) => {
        event.preventDefault();
        if (threadId) openThread(threadId);
        else if (href) projects().copy(href);
      }}
    >
      {children}
    </a>
  );
}

const remarkPlugins = [remarkGfm];
const rehypePlugins = [rehypeSanitize];
const components = { a: Anchor };

const Markdown = memo(function Markdown({ text }: { text: string }) {
  return (
    <div className="markdown">
      <ReactMarkdown
        remarkPlugins={remarkPlugins}
        rehypePlugins={rehypePlugins}
        components={components}
      >
        {text}
      </ReactMarkdown>
    </div>
  );
});

export function StatusBadge({ status }: { status: ProjectThreadStatus }) {
  return <span className={`badge badge-${status}`}>{STATUS_LABELS[status]}</span>;
}

export function SessionCard({ session }: { session: ProjectSession }) {
  const { stepsCompleted, stepsTotal } = session;
  const progress =
    stepsCompleted !== null && stepsTotal !== null && stepsTotal > 0
      ? { done: stepsCompleted, total: stepsTotal }
      : null;
  return (
    <div className="session">
      <div className="session-head">
        <span className="session-title">{session.title}</span>
        {session.state && (
          <span className={`badge badge-${session.state}`}>{session.state.replace(/_/g, " ")}</span>
        )}
      </div>
      {progress && (
        <div className="session-progress">
          <span className="session-bar">
            <span style={{ width: `${Math.min(100, (progress.done / progress.total) * 100)}%` }} />
          </span>
          <span className="dim">
            {progress.done} of {progress.total} steps
          </span>
        </div>
      )}
      {session.currentStep && <div className="session-step">{session.currentStep}</div>}
    </div>
  );
}

function Notice({ notice, at }: { notice: ProjectNotice; at: string }) {
  const openThread = useContext(OpenThreadContext);
  const [headline = "", ...rest] = notice.text.split("\n");
  const more = [rest.join("\n").trim(), notice.detail ?? ""].filter(Boolean).join("\n\n");
  const { threadId } = notice;
  return (
    <div className="notice">
      {more ? (
        <details>
          <summary>
            {headline} <span className="dim">{at}</span>
          </summary>
          <pre>{more}</pre>
        </details>
      ) : (
        <span>
          {headline} <span className="dim">{at}</span>
        </span>
      )}
      {threadId && (
        <button type="button" className="link" onClick={() => openThread(threadId)}>
          Open thread
        </button>
      )}
    </div>
  );
}

const formatSize = (bytes: number) =>
  bytes >= 1_000_000
    ? `${(bytes / 1_000_000).toFixed(1)} MB`
    : `${Math.max(1, Math.round(bytes / 1000))} kB`;

export const MessageRow = memo(function MessageRow({
  message,
  coordinatorSessionId,
  now,
  inThread,
}: {
  message: ProjectMessage;
  coordinatorSessionId: string | null;
  now: number;
  inThread: boolean;
}) {
  const openThread = useContext(OpenThreadContext);
  const at = formatAge(message.createdAt, now);
  if (message.notice) return <Notice notice={message.notice} at={at} />;

  const fromCoordinator = message.sessionId !== null && message.sessionId === coordinatorSessionId;
  const author =
    message.author === "you" ? "You" : inThread && fromCoordinator ? "Coordinator" : "Claude";
  const mentioned = inThread
    ? []
    : message.mentionedThreadIds.filter((threadId) => threadId !== message.threadId);
  const startsThread = !inThread && message.threadStatus !== null;

  return (
    <article className={`message message-${message.author}`}>
      <header className="message-head">
        <span className="message-author">{author}</span>
        <time className="dim" dateTime={message.createdAt} title={message.createdAt}>
          {at}
        </time>
        {message.hasUnread && !inThread && <span className="unread-dot" title="Unread" />}
      </header>
      <Markdown text={message.body} />
      {message.files.length > 0 && (
        <div className="files">
          {message.files.map((file) => (
            <span key={file.id} className="file" title={file.path ?? file.filename}>
              <FileText size={13} />
              {file.filename}
              {file.sizeBytes !== null && <span className="dim">{formatSize(file.sizeBytes)}</span>}
            </span>
          ))}
        </div>
      )}
      {message.sessions.map((session) => (
        <SessionCard key={session.id} session={session} />
      ))}
      {(startsThread || mentioned.length > 0) && (
        <div className="message-threads">
          {startsThread && message.threadStatus && (
            <button type="button" className="thread-chip" onClick={() => openThread(message.id)}>
              <MessagesSquare size={13} />
              {message.replyCount} {message.replyCount === 1 ? "reply" : "replies"}
              <StatusBadge status={message.threadStatus} />
            </button>
          )}
          {mentioned.map((threadId) => (
            <button
              key={threadId}
              type="button"
              className="thread-chip"
              onClick={() => openThread(threadId)}
            >
              <MessagesSquare size={13} />
              Open thread
            </button>
          ))}
        </div>
      )}
    </article>
  );
});
