import { Check, Circle, FileText, LoaderCircle, MessagesSquare } from "lucide-react";
import { type ComponentProps, memo, useState } from "react";
import ReactMarkdown from "react-markdown";
import rehypeSanitize from "rehype-sanitize";
import remarkGfm from "remark-gfm";
import type {
  ProjectCardBlock,
  ProjectDecision,
  ProjectMessage,
  ProjectStep,
} from "../shared/projects";
import { formatAge } from "../ui/format";
import { useProjectView } from "./context";
import { type PendingMessage, projects } from "./data";
import type { ActivityItem, Checklist, Row } from "./rows";
import {
  STATUS_WORDS,
  type ThreadSectionId,
  threadSection,
  threadSummary,
  threadTitle,
} from "./threads";

const THREAD_LINK = /^#(cmsg_[A-Za-z0-9_-]+)$/;

function Anchor({ href, children }: ComponentProps<"a">) {
  const { openThread } = useProjectView();
  const threadId = href?.match(THREAD_LINK)?.[1];
  return (
    <a
      href={href}
      title={threadId ? "View thread" : href ? `${href} (click to copy)` : undefined}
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

export const Markdown = memo(function Markdown({ text }: { text: string }) {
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

export function StatusBadge({ section }: { section: ThreadSectionId }) {
  return <span className={`badge badge-${section}`}>{STATUS_WORDS[section]}</span>;
}

export function StatusIcon({ section }: { section: ThreadSectionId }) {
  if (section === "running") return <LoaderCircle size={14} className="status-icon spin" />;
  if (section === "done") return <Check size={14} className="status-icon status-done" />;
  return <Circle size={10} className={`status-icon status-${section}`} />;
}

function Steps({ steps }: { steps: ProjectStep[] }) {
  return (
    <ol className="steps">
      {steps.map((step, index) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: a checklist's steps have no ids
        <li key={index} className={`step step-${step.state}`}>
          {step.state === "done" ? (
            <Check size={13} />
          ) : step.state === "active" ? (
            <LoaderCircle size={13} className="spin" />
          ) : (
            <Circle size={9} />
          )}
          <span>{step.text}</span>
        </li>
      ))}
    </ol>
  );
}

export function ChecklistCard({ checklist, working }: { checklist: Checklist; working: boolean }) {
  const done = checklist.steps.filter((step) => step.state === "done").length;
  const steps = working
    ? checklist.steps
    : checklist.steps.map((step) =>
        step.state === "active" ? { ...step, state: "pending" as const } : step,
      );
  return (
    <details className="card checklist" open={working}>
      <summary className="card-head">
        <span className="card-title">{checklist.title}</span>
        <span className="dim">
          {done} of {checklist.steps.length}
        </span>
      </summary>
      <Steps steps={steps} />
    </details>
  );
}

export function ThreadCard({ thread }: { thread: ProjectMessage }) {
  const { now, openThread, data } = useProjectView();
  const section =
    data.working[thread.id] && thread.resolvedAt === null ? "running" : threadSection(thread, now);
  return (
    <button type="button" className="card thread-card" onClick={() => openThread(thread.id)}>
      <span className="card-head">
        <span className="card-title">
          <StatusIcon section={section} />
          {threadTitle(thread)}
        </span>
        {thread.hasUnread && <span className="unread-dot" title="Unread" />}
      </span>
      <span className="thread-card-summary">{threadSummary(thread, section)}</span>
      <span className="thread-card-foot dim">
        <MessagesSquare size={13} />
        {thread.replyCount} {thread.replyCount === 1 ? "reply" : "replies"}
        <span className="link">View thread</span>
      </span>
    </button>
  );
}

function ActivityRow({ items, at }: { items: ActivityItem[]; at: string }) {
  const { openThread } = useProjectView();
  const last = items.at(-1);
  if (!last) return null;
  const details = items.filter((item) => item.detail !== null || items.length > 1);
  const threadId = last.threadId;
  return (
    <div className="activity">
      {details.length > 0 ? (
        <details>
          <summary>
            {last.text}
            {items.length > 1 && <span className="count">{items.length}</span>}
            <span className="dim">{at}</span>
          </summary>
          {details.map((item, index) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: folded notices have no ids
            <div key={index} className="activity-item">
              <div>{item.text}</div>
              {item.detail && <pre>{item.detail}</pre>}
            </div>
          ))}
        </details>
      ) : (
        <span>
          {last.text} <span className="dim">{at}</span>
        </span>
      )}
      {threadId && (
        <button type="button" className="link" onClick={() => openThread(threadId)}>
          View thread
        </button>
      )}
    </div>
  );
}

function useAction() {
  const [state, setState] = useState<{ busy: boolean; problem: string | null }>({
    busy: false,
    problem: null,
  });
  const run = (action: Promise<string | null>) => {
    setState({ busy: true, problem: null });
    action.then((problem) => setState({ busy: problem === null, problem }));
  };
  return { ...state, run };
}

function DecisionCard({
  id,
  decision,
  outcome,
}: {
  id: string;
  decision: ProjectDecision;
  outcome: string | null;
}) {
  const { data } = useProjectView();
  const action = useAction();
  const open = outcome === null;
  const locked = !open || action.busy;
  return (
    <div className="card decision">
      <div className="card-head">
        <span className="card-kicker">Decision</span>
        {!open && <span className="badge">{outcome.replace(/_/g, " ")}</span>}
      </div>
      <div className="card-title">{decision.question}</div>
      {decision.recommended !== null && decision.reason && (
        <div className="decision-reason">{decision.reason}</div>
      )}
      <div className="decision-options">
        {decision.options.map((option, index) => (
          <button
            // biome-ignore lint/suspicious/noArrayIndexKey: an option is named by its position
            key={index}
            type="button"
            className="decision-option"
            disabled={locked}
            onClick={() => action.run(data.actions.choose(id, { optionIndex: index }))}
          >
            <span className="decision-label">
              {option.label}
              {decision.recommended === index && <span className="badge">Recommended</span>}
            </span>
            {option.consequence && <span className="dim">{option.consequence}</span>}
          </button>
        ))}
      </div>
      {open && (
        <div className="card-foot">
          <button
            type="button"
            className="button"
            disabled={locked}
            onClick={() => action.run(data.actions.choose(id, { skip: true }))}
          >
            Skip
          </button>
          <span className="dim">
            {action.busy ? "Waiting for Claude…" : "Or just reply in chat."}
          </span>
        </div>
      )}
      {action.problem && <div className="problem">{action.problem}</div>}
    </div>
  );
}

function Block({
  block,
  locked,
  onPress,
}: {
  block: ProjectCardBlock;
  locked: boolean;
  onPress: (actionId: string) => void;
}) {
  if (block.type === "header") return <div className="card-title">{block.text}</div>;
  if (block.type === "context") return <div className="block-context dim">{block.text}</div>;
  if (block.type === "divider") return <hr className="block-divider" />;
  if (block.type === "section") {
    return (
      <div className="block-section">
        {block.label && <div className="card-kicker">{block.label}</div>}
        <Markdown text={block.text} />
      </div>
    );
  }
  if (block.type === "fields") {
    return (
      <dl className="block-fields">
        {block.fields.map((field, index) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: a card's cells have no ids
          <div key={index} className={field.tone ? `tone-${field.tone}` : undefined}>
            {field.label && <dt className="dim">{field.label}</dt>}
            <dd>{field.value}</dd>
          </div>
        ))}
      </dl>
    );
  }
  if (block.type === "table") {
    return (
      <div className="markdown">
        <table>
          <thead>
            <tr>
              {block.headers.map((header, index) => (
                // biome-ignore lint/suspicious/noArrayIndexKey: a card's cells have no ids
                <th key={index}>{header}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {block.rows.map((row, index) => (
              // biome-ignore lint/suspicious/noArrayIndexKey: a card's rows have no ids
              <tr key={index}>
                {row.map((cell, column) => (
                  // biome-ignore lint/suspicious/noArrayIndexKey: a card's cells have no ids
                  <td key={column}>{cell}</td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    );
  }
  if (block.type === "progress") {
    const share = block.max > 0 ? Math.min(100, (block.value / block.max) * 100) : 0;
    return (
      <div className="block-progress">
        <span className="bar">
          <span style={{ width: `${share}%` }} />
        </span>
        <span className="dim">{block.label ?? `${block.value} of ${block.max}`}</span>
      </div>
    );
  }
  return (
    <div className="card-foot">
      {block.buttons.map((button) => (
        <button
          key={button.id}
          type="button"
          className={`button button-${button.style}`}
          disabled={locked}
          onClick={() => onPress(button.id)}
        >
          {button.label}
        </button>
      ))}
    </div>
  );
}

function BlocksCard({
  id,
  blocks,
  open,
}: {
  id: string;
  blocks: ProjectCardBlock[];
  open: boolean;
}) {
  const { data } = useProjectView();
  const action = useAction();
  return (
    <div className="card">
      {blocks.map((block, index) => (
        <Block
          // biome-ignore lint/suspicious/noArrayIndexKey: a card's blocks have no ids
          key={index}
          block={block}
          locked={!open || action.busy}
          onPress={(actionId) => action.run(data.actions.press(id, actionId))}
        />
      ))}
      {action.busy && <div className="dim">Waiting for Claude…</div>}
      {action.problem && <div className="problem">{action.problem}</div>}
    </div>
  );
}

const formatSize = (bytes: number) =>
  bytes >= 1_000_000
    ? `${(bytes / 1_000_000).toFixed(1)} MB`
    : `${Math.max(1, Math.round(bytes / 1000))} kB`;

function MessageView({
  message,
  routedTo,
  inThread,
}: {
  message: ProjectMessage;
  routedTo: string[];
  inThread: boolean;
}) {
  const { project, now, threadsById, openThread, openOutput } = useProjectView();
  const mine =
    message.authorAccountId !== null && message.authorAccountId === project.viewerAccountId;
  const author = message.authorAccountId === null ? "Claude" : mine ? "You" : "Member";
  const fromCoordinator =
    message.sessionId !== null && message.sessionId === project.coordinatorSessionId;
  const thread = inThread
    ? undefined
    : (threadsById.get(message.id) ?? (message.isThread ? message : undefined));
  const firstRouted = routedTo[0];
  const routedThread = firstRouted ? threadsById.get(firstRouted) : undefined;

  return (
    <article
      className={`message ${mine ? "message-mine" : ""} ${message.authorAccountId === null ? "message-claude" : ""}`}
    >
      <header className="message-head">
        <span className="message-author">{author}</span>
        {inThread && fromCoordinator && <span className="tag">coordinator</span>}
        <time className="dim" dateTime={message.createdAt} title={message.createdAt}>
          {formatAge(message.createdAt, now)}
        </time>
        {message.editedAt && <span className="dim">(edited)</span>}
      </header>
      {message.body && <Markdown text={message.body} />}
      {(message.files.length > 0 || message.attachments.length > 0) && (
        <div className="chips">
          {message.attachments.map((attachment) => (
            <span key={attachment.id} className="chip">
              <FileText size={13} />
              {attachment.filename}
            </span>
          ))}
          {message.files.map((file) => (
            <button
              key={file.id}
              type="button"
              className="chip chip-button"
              title={file.path ?? file.filename}
              onClick={() => openOutput(file)}
            >
              <FileText size={13} />
              {file.filename}
              {file.sizeBytes !== null && <span className="dim">{formatSize(file.sizeBytes)}</span>}
            </button>
          ))}
        </div>
      )}
      {message.reactions.length > 0 && (
        <div className="chips">
          {message.reactions.map((reaction) => (
            <span key={reaction.emoji} className={reaction.mine ? "chip chip-mine" : "chip"}>
              {reaction.emoji} {reaction.count}
            </span>
          ))}
        </div>
      )}
      {firstRouted && (
        <button type="button" className="routed link" onClick={() => openThread(firstRouted)}>
          {routedTo.length > 1
            ? `Sent to ${routedTo.length} threads`
            : routedThread
              ? `Sent to a thread: ${threadTitle(routedThread)}`
              : "Sent to a thread"}
        </button>
      )}
      {thread && <ThreadCard thread={thread} />}
    </article>
  );
}

export const RowView = memo(function RowView({ row, inThread }: { row: Row; inThread: boolean }) {
  const { now, threadsById } = useProjectView();
  if (row.kind === "message") {
    return <MessageView message={row.message} routedTo={row.routedTo} inThread={inThread} />;
  }
  const at = formatAge(row.at, now);
  if (row.kind === "activity") return <ActivityRow items={row.items} at={at} />;
  if (row.kind === "decision") {
    return <DecisionCard id={row.id} decision={row.decision} outcome={row.outcome} />;
  }
  if (row.kind === "card") return <BlocksCard id={row.id} blocks={row.blocks} open={row.open} />;
  if (row.kind === "note") {
    return (
      <div className={row.failed ? "activity activity-failed" : "activity"}>
        <span>
          {row.text} <span className="dim">{at}</span>
        </span>
      </div>
    );
  }
  const thread = row.threadId === null ? undefined : threadsById.get(row.threadId);
  return (
    <div className="thread-started">
      <div className="activity">
        <span>
          I created a thread <span className="dim">{at}</span>
        </span>
      </div>
      {thread && !inThread && <ThreadCard thread={thread} />}
    </div>
  );
});

export function PendingRow({ item }: { item: PendingMessage }) {
  const { data } = useProjectView();
  return (
    <article className="message message-mine message-pending">
      <header className="message-head">
        <span className="message-author">You</span>
        <span className="dim">{item.problem === null ? "Sending…" : "Not sent"}</span>
      </header>
      <Markdown text={item.body} />
      {item.problem !== null && (
        <div className="pending-problem">
          <span>{item.problem}</span>
          <button type="button" className="link" onClick={() => data.retry(item)}>
            Try again
          </button>
          <button type="button" className="link" onClick={() => data.discard(item)}>
            Discard
          </button>
        </div>
      )}
    </article>
  );
}
