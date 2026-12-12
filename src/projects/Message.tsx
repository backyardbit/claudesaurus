import {
  AlarmClock,
  Brain,
  CalendarClock,
  ChevronRight,
  Circle,
  CircleAlert,
  CircleCheck,
  CircleDashed,
  CircleHelp,
  CornerDownRight,
  Cpu,
  ExternalLink,
  Eye,
  File,
  FileCode,
  FileImage,
  FileSpreadsheet,
  FileText,
  GitBranch,
  LoaderCircle,
  type LucideIcon,
  MessageSquare,
  PencilLine,
  Play,
  RotateCw,
  Settings2,
  Sparkle,
  Star,
  Trash2,
  Waypoints,
} from "lucide-react";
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
import { ProjectLogo } from "../ui/components/ProjectLogo";
import { formatAge } from "../ui/format";
import { useProjectView } from "./context";
import { type PendingMessage, projects } from "./data";
import { threadLink } from "./links";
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
      title={threadId ? "View thread" : href}
      onClick={(event) => {
        event.preventDefault();
        if (threadId) openThread(threadId);
        else if (href?.startsWith("https://")) projects().open(href);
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

const STATUS_ICONS = {
  review: Eye,
  needs: CircleAlert,
  running: LoaderCircle,
  idle: CircleDashed,
  later: AlarmClock,
  done: CircleCheck,
} as const satisfies Record<ThreadSectionId, LucideIcon>;

export function StatusIcon({ section, size = 15 }: { section: ThreadSectionId; size?: number }) {
  const Icon = STATUS_ICONS[section];
  return (
    <span className={`status status-${section}`} title={STATUS_WORDS[section]}>
      <Icon size={size} className={section === "running" ? "spin" : undefined} />
    </span>
  );
}

const FILE_ICONS: [RegExp, LucideIcon][] = [
  [/\.(csv|tsv|xlsx?)$/i, FileSpreadsheet],
  [/\.(png|jpe?g|gif|svg|webp)$/i, FileImage],
  [/\.(json|ya?ml|py|ts|tsx|js|sh|sql|html|css)$/i, FileCode],
  [/\.(md|txt|log|pdf|docx?)$/i, FileText],
];

export function FileIcon({ name, size = 14 }: { name: string; size?: number }) {
  const Icon = FILE_ICONS.find(([pattern]) => pattern.test(name))?.[1] ?? File;
  return <Icon size={size} />;
}

export const formatSize = (bytes: number) =>
  bytes >= 1_000_000
    ? `${(bytes / 1_000_000).toFixed(1)} MB`
    : `${Math.max(1, Math.round(bytes / 1000))} kB`;

function Steps({ steps }: { steps: ProjectStep[] }) {
  return (
    <ol className="steps">
      {steps.map((step, index) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: a checklist's steps have no ids
        <li key={index} className={`step step-${step.state}`}>
          {step.state === "done" ? (
            <CircleCheck size={14} />
          ) : step.state === "active" ? (
            <LoaderCircle size={14} className="spin" />
          ) : (
            <Circle size={14} />
          )}
          <span>{step.text}</span>
        </li>
      ))}
    </ol>
  );
}

export function ChecklistCard({ checklist, working }: { checklist: Checklist; working: boolean }) {
  const done = checklist.steps.filter((step) => step.state === "done").length;
  const total = checklist.steps.length;
  const steps = working
    ? checklist.steps
    : checklist.steps.map((step) =>
        step.state === "active" ? { ...step, state: "pending" as const } : step,
      );
  return (
    <details className="card checklist" open={working}>
      <summary className="card-head">
        <span className="card-title">{checklist.title}</span>
        <span className="meter" title={`${done} of ${total} steps done`}>
          <span className="meter-bar">
            <span style={{ width: `${total > 0 ? (done / total) * 100 : 0}%` }} />
          </span>
          {done}/{total}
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
    <button
      type="button"
      className={`thread-card thread-card-${section}`}
      title="View thread"
      onClick={() => openThread(thread.id)}
    >
      <StatusIcon section={section} />
      <span className="thread-card-text">
        <span className="thread-card-title">{threadTitle(thread)}</span>
        <span className="thread-card-summary">{threadSummary(thread, section)}</span>
      </span>
      <span className="thread-card-side">
        {thread.hasUnread && <span className="unread-dot" title="Unread" />}
        {thread.replyCount > 0 && (
          <span className="count" title={`${thread.replyCount} replies`}>
            <MessageSquare size={12} />
            {thread.replyCount}
          </span>
        )}
        <ChevronRight size={15} />
      </span>
    </button>
  );
}

const ACTIVITY_ICONS = new Map<string, LucideIcon>([
  ["send_message", CornerDownRight],
  ["message_thread", CornerDownRight],
  ["update_memory", Brain],
  ["set_thread_resolved", CircleCheck],
  ["start_thread_session", Play],
  ["add_repo", GitBranch],
  ["update_project_settings", Settings2],
  ["switch_model", Cpu],
  ["create_trigger", CalendarClock],
]);

function ActivityRow({ items, at }: { items: ActivityItem[]; at: string }) {
  const { openThread } = useProjectView();
  const last = items.at(-1);
  if (!last) return null;
  const Icon = (last.tool !== null && ACTIVITY_ICONS.get(last.tool)) || Sparkle;
  const details = items.filter((item) => item.detail !== null || items.length > 1);
  const threadId = last.threadId;
  const line = (
    <>
      <Icon size={13} />
      <span>{last.text}</span>
      {items.length > 1 && <span className="count">{items.length}</span>}
      <time>{at}</time>
    </>
  );
  return (
    <div className="activity">
      {details.length > 0 ? (
        <details>
          <summary>{line}</summary>
          {details.map((item, index) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: folded notices have no ids
            <div key={index} className="activity-item">
              <div>{item.text}</div>
              {item.detail && <pre>{item.detail}</pre>}
            </div>
          ))}
        </details>
      ) : (
        <span className="activity-line">{line}</span>
      )}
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
  threadId,
  decision,
  outcome,
}: {
  threadId: string;
  decision: ProjectDecision;
  outcome: string | null;
}) {
  const { project } = useProjectView();
  const open = outcome === null;
  return (
    <div className={open ? "card decision" : "card decision decision-closed"}>
      <div className="card-head">
        <span className="card-title">
          <CircleHelp size={15} className="accent" />
          {decision.question}
        </span>
        {!open && (
          <span className="tag" title="How this decision ended">
            <CircleCheck size={12} />
            {outcome.replace(/_/g, " ")}
          </span>
        )}
      </div>
      {decision.recommended !== null && decision.reason && (
        <div className="decision-reason">{decision.reason}</div>
      )}
      <div className="decision-options">
        {decision.options.map((option, index) => (
          <div
            // biome-ignore lint/suspicious/noArrayIndexKey: an option is named by its position
            key={index}
            className={
              outcome === option.label ? "decision-option decision-chosen" : "decision-option"
            }
          >
            {outcome === option.label ? <CircleCheck size={15} /> : <Circle size={15} />}
            <span className="decision-text">
              <span className="decision-label">
                {option.label}
                {decision.recommended === index && (
                  <span className="recommended" title="Recommended">
                    <Star size={12} />
                  </span>
                )}
              </span>
              {option.consequence && <span className="dim">{option.consequence}</span>}
            </span>
          </div>
        ))}
      </div>
      {open && (
        <div className="card-foot">
          <button
            type="button"
            className="button button-primary"
            onClick={() => projects().open(threadLink(project.id, threadId))}
          >
            <ExternalLink size={14} />
            Answer in Claude
          </button>
          <span className="card-note">
            Claude’s servers only take this answer from the Claude app.
          </span>
        </div>
      )}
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
  onPress: ((actionId: string) => void) | null;
}) {
  if (block.type === "header") return <div className="card-title">{block.text}</div>;
  if (block.type === "context") return <div className="block-context">{block.text}</div>;
  if (block.type === "divider") return <hr className="block-divider" />;
  if (block.type === "section") {
    return (
      <div className="block-section">
        {block.label && <div className="block-label">{block.label}</div>}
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
            {field.label && <dt>{field.label}</dt>}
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
      <div className="meter">
        <span className="meter-bar">
          <span style={{ width: `${share}%` }} />
        </span>
        {block.label ?? `${block.value}/${block.max}`}
      </div>
    );
  }
  if (onPress === null) return null;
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
  decisionThreadId,
}: {
  id: string;
  blocks: ProjectCardBlock[];
  open: boolean;
  decisionThreadId: string | null;
}) {
  const { data, project, openThread } = useProjectView();
  const action = useAction();
  return (
    <div className={open ? "card" : "card card-closed"}>
      {blocks.map((block, index) => (
        <Block
          // biome-ignore lint/suspicious/noArrayIndexKey: a card's blocks have no ids
          key={index}
          block={block}
          locked={!open || action.busy}
          onPress={
            decisionThreadId === null
              ? (actionId) => action.run(data.actions.press(id, actionId))
              : null
          }
        />
      ))}
      {open && decisionThreadId !== null && (
        <div className="card-foot">
          <button
            type="button"
            className="button button-primary"
            onClick={() => projects().open(threadLink(project.id, decisionThreadId))}
          >
            <ExternalLink size={14} />
            Answer in Claude
          </button>
          <button type="button" className="button" onClick={() => openThread(decisionThreadId)}>
            <MessageSquare size={14} />
            View thread
          </button>
        </div>
      )}
      {action.busy && <div className="card-note">Waiting for Claude…</div>}
      {action.problem && <div className="problem">{action.problem}</div>}
    </div>
  );
}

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
  const fromClaude = message.authorAccountId === null;
  const mine = !fromClaude && message.authorAccountId === project.viewerAccountId;
  const fromCoordinator =
    message.sessionId !== null && message.sessionId === project.coordinatorSessionId;
  const thread = inThread
    ? undefined
    : (threadsById.get(message.id) ?? (message.isThread ? message : undefined));
  const firstRouted = routedTo[0];
  const routedThread = firstRouted ? threadsById.get(firstRouted) : undefined;
  const at = formatAge(message.createdAt, now);

  return (
    <article
      className={mine ? "message message-mine" : "message"}
      title={mine ? `You, ${at}` : undefined}
    >
      {!mine && (
        <header className="message-head">
          {fromClaude ? (
            <ProjectLogo icon={project.icon} color={project.color} size={20} />
          ) : (
            <span className="message-author">Member</span>
          )}
          {fromClaude && <span className="message-author">Claude</span>}
          {inThread && fromClaude && fromCoordinator && (
            <span className="hint" title="From the project’s coordinator">
              <Waypoints size={13} />
            </span>
          )}
          <time dateTime={message.createdAt} title={message.createdAt}>
            {at}
          </time>
          {message.editedAt && (
            <span className="hint" title="Edited">
              <PencilLine size={12} />
            </span>
          )}
        </header>
      )}
      {message.body && <Markdown text={message.body} />}
      {(message.files.length > 0 || message.attachments.length > 0) && (
        <div className="chips">
          {message.attachments.map((attachment) => (
            <span key={attachment.id} className="chip">
              <FileIcon name={attachment.filename} />
              <span>{attachment.filename}</span>
            </span>
          ))}
          {message.files.map((file) => (
            <button
              key={file.id}
              type="button"
              className="chip chip-button"
              title={`Preview ${file.path ?? file.filename}`}
              onClick={() => openOutput(file)}
            >
              <FileIcon name={file.filename} />
              <span>{file.filename}</span>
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
        <button
          type="button"
          className="routed"
          title="Sent to a thread"
          onClick={() => openThread(firstRouted)}
        >
          <CornerDownRight size={13} />
          {routedTo.length > 1
            ? `${routedTo.length} threads`
            : routedThread
              ? threadTitle(routedThread)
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
    return <DecisionCard threadId={row.threadId} decision={row.decision} outcome={row.outcome} />;
  }
  if (row.kind === "card") {
    return (
      <BlocksCard
        id={row.id}
        blocks={row.blocks}
        open={row.open}
        decisionThreadId={row.decisionThreadId}
      />
    );
  }
  if (row.kind === "note") {
    return (
      <div className={row.failed ? "activity activity-failed" : "activity"}>
        <span className="activity-line">
          {row.failed ? <CircleAlert size={13} /> : <Sparkle size={13} />}
          <span>{row.text}</span>
          <time>{at}</time>
        </span>
      </div>
    );
  }
  const thread = row.threadId === null ? undefined : threadsById.get(row.threadId);
  if (thread && !inThread) return <ThreadCard thread={thread} />;
  return (
    <div className="activity">
      <span className="activity-line">
        <Play size={13} />
        <span>I created a thread</span>
        <time>{at}</time>
      </span>
    </div>
  );
});

export function PendingRow({ item }: { item: PendingMessage }) {
  const { data } = useProjectView();
  return (
    <article className="message message-mine message-pending">
      <Markdown text={item.body} />
      {item.problem === null ? (
        <span className="pending-state" title="Sending">
          <LoaderCircle size={13} className="spin" />
        </span>
      ) : (
        <div className="pending-problem">
          <CircleAlert size={14} />
          <span>{item.problem}</span>
          <button
            type="button"
            className="icon-button icon-button-small"
            title="Try again"
            onClick={() => data.retry(item)}
          >
            <RotateCw size={14} />
          </button>
          <button
            type="button"
            className="icon-button icon-button-small"
            title="Discard"
            onClick={() => data.discard(item)}
          >
            <Trash2 size={14} />
          </button>
        </div>
      )}
    </article>
  );
}
