import {
  ChevronDown,
  ChevronRight,
  CircleAlert,
  FileDiff,
  GitFork,
  GlobeCheck,
  Info,
  Terminal,
  TriangleAlert,
} from "lucide-react";
import { memo, useMemo, useRef, useState } from "react";
import { formatDuration } from "../format";
import { isMessageCall, isSpawnCall } from "../spawnCalls";
import {
  type Item,
  type PermissionRequest,
  type ToolState,
  type TurnTime,
  useAppState,
} from "../store";
import { foldRuns, type Run } from "../toolRuns";
import { isWorkflowCall } from "../workflow";
import { Markdown } from "./Markdown";
import { Permission } from "./Permission";
import {
  BackgroundUpdate,
  isBackgroundUpdate,
  isParentMessage,
  isSubagentUpdate,
  MessageCall,
  ParentMessage,
  SubagentCard,
  SubagentUpdate,
} from "./Subagents";
import { WorkflowCard } from "./Swarms";
import {
  BackgroundContext,
  editStats,
  showsChildren,
  ToolCall,
  toolFile,
  writtenPage,
} from "./ToolCall";

const COMPACTION_LABELS = new Map([
  ["in_progress", "Compacting the conversation…"],
  ["failed", "Compaction failed"],
  ["cancelled", "Compaction cancelled"],
]);

function Thought({ text, startedAt, endedAt, timed }: Extract<Item, { kind: "thought" }>) {
  const [open, setOpen] = useState(false);
  const label =
    endedAt === null
      ? "Thinking…"
      : timed
        ? `Thought for ${formatDuration(endedAt - startedAt)}`
        : "Thought";
  return (
    <div className="thought">
      <button type="button" className="thought-row" onClick={() => setOpen(!open)}>
        {label} <ChevronRight size={13} className={`chevron ${open ? "open" : ""}`} />
      </button>
      {open && (
        <div className="thought-body">
          <Markdown text={text} />
        </div>
      )}
    </div>
  );
}

type ItemListProps = { items: Item[]; permissions: PermissionRequest[]; streaming: boolean };

export function ItemList({ items, permissions, streaming }: ItemListProps) {
  return items.map((item, i) => (
    <ItemView
      key={item.id}
      item={item}
      permissions={permissions}
      streaming={streaming && i === items.length - 1}
    />
  ));
}

const browserPrefix = '::browser-complete{title="';

function AssistantMessage({ text, streaming }: { text: string; streaming: boolean }) {
  const message = text.trimStart();
  const completion =
    /^::browser-complete\{title="((?:[^"\\\r\n]|\\["\\])+)"\}[ \t]*(?:\r?\n|$)/.exec(message);
  const title = completion?.[1]?.replace(/\\(["\\])/g, "$1").trim();
  if (completion && title) {
    const rest = message.slice(completion[0].length);
    return (
      <>
        <div className="tool-row">
          <span className="tool-icon">
            <GlobeCheck size={16} aria-hidden="true" />
          </span>
          <span className="tool-label">Browser</span>
          <span className="tool-detail">{title}</span>
        </div>
        {rest.trim() && <Markdown text={rest} streaming={streaming} />}
      </>
    );
  }
  if (
    streaming &&
    message.startsWith("::") &&
    (browserPrefix.startsWith(message) ||
      (message.startsWith(browserPrefix) && !message.includes("\n") && !message.includes('"}')))
  ) {
    return null;
  }
  return <Markdown text={text} streaming={streaming} />;
}

const ItemView = memo(function ItemView({
  item,
  permissions,
  streaming,
}: {
  item: Item;
  permissions: PermissionRequest[];
  streaming: boolean;
}) {
  switch (item.kind) {
    case "user":
      if (isSubagentUpdate(item.text)) return <SubagentUpdate text={item.text} />;
      if (isBackgroundUpdate(item.text)) return <BackgroundUpdate text={item.text} />;
      if (isParentMessage(item.text)) return <ParentMessage text={item.text} />;
      return (
        <div className="user" data-prompt={item.id}>
          <div className="bubble">
            {item.images.map((image, i) => (
              <img
                // biome-ignore lint/suspicious/noArrayIndexKey: a message's images never move, and two can share any prefix
                key={i}
                src={`data:${image.mimeType};base64,${image.data}`}
                alt="Attachment"
              />
            ))}
            {item.text}
          </div>
        </div>
      );
    case "assistant":
      return <AssistantMessage text={item.text} streaming={streaming} />;
    case "thought":
      return <Thought {...item} />;
    case "tool": {
      const { tool } = item;
      const body = isSpawnCall(tool) ? (
        <SubagentCard tool={tool} />
      ) : isWorkflowCall(tool) ? (
        <WorkflowCard tool={tool} />
      ) : isMessageCall(tool) ? (
        <MessageCall tool={tool} />
      ) : (
        <ToolCall
          tool={tool}
          holdsPrompt={holdsPrompt(item, permissions)}
          renderChildren={(children) => (
            <ItemList items={children} permissions={permissions} streaming={streaming} />
          )}
        />
      );
      return (
        <div data-tool={tool.toolCallId}>
          {body}
          {permissions
            .filter((r) => r.toolCall.toolCallId === tool.toolCallId)
            .map((r) => (
              <Permission key={r.requestId} request={r} />
            ))}
        </div>
      );
    }
    case "bash":
      return (
        <details className="bash-result" open={!!item.result}>
          <summary>
            <Terminal size={16} />
            <strong>{item.result ? "You ran" : "Running"}</strong>
            <code>{item.command}</code>
            {item.result && (
              <>
                {item.result.status !== "Exit 0" && (
                  <span className="removed">{item.result.status}</span>
                )}
                <span className="added">✓ Added to context</span>
              </>
            )}
            <ChevronRight size={14} />
          </summary>
          {item.result && <pre>{item.result.output || "No output"}</pre>}
        </details>
      );
    case "notice":
      return (
        <div className={`notice ${item.severity}`}>
          {item.severity === "error" ? (
            <CircleAlert size={15} />
          ) : item.severity === "warning" ? (
            <TriangleAlert size={15} />
          ) : (
            <Info size={15} />
          )}
          <div>
            <strong>{item.title}</strong>
            {item.description && <div>{item.description}</div>}
          </div>
        </div>
      );
    case "fork":
      return (
        <div className="compaction">
          <div className="compaction-line">
            <GitFork size={13} />
            Forked from {item.from}
          </div>
        </div>
      );
    case "compaction":
      return (
        <div className={item.status === "failed" ? "compaction failed" : "compaction"}>
          <div className="compaction-line">
            {COMPACTION_LABELS.get(item.status) ?? "Conversation compacted"}
          </div>
          {item.error && <div className="compaction-line">{item.error}</div>}
          {item.summary.trim() !== "" && (
            <details>
              <summary>Summary</summary>
              <div className="compaction-summary">
                <Markdown text={item.summary} streaming={item.status === "in_progress"} />
              </div>
            </details>
          )}
        </div>
      );
    default:
      return (
        <div className="notice error">
          <CircleAlert size={15} />
          <div>{item.message}</div>
        </div>
      );
  }
});

function toolCallIds(items: Item[], found = new Set<string>()) {
  for (const item of items) {
    if (item.kind !== "tool") continue;
    found.add(item.tool.toolCallId);
    if (showsChildren(item.tool)) toolCallIds(item.tool.children, found);
  }
  return found;
}

function holdsPrompt(item: Item, permissions: PermissionRequest[]) {
  if (permissions.length === 0) return false;
  const calls = toolCallIds([item]);
  return permissions.some((r) => calls.has(r.toolCall.toolCallId));
}

const sameItems = (a: Run, b: Run) =>
  a === b || (a.length === b.length && a.every((item, i) => item === b[i]));

type ToolRunProps = { items: Run; permissions: PermissionRequest[]; streaming: boolean };

const ToolRun = memo(
  function ToolRun({ items, permissions, streaming }: ToolRunProps) {
    const [open, setOpen] = useState(false);
    const latest = items.at(-1);
    const shown = open
      ? items
      : items.filter((item) => item === latest || holdsPrompt(item, permissions));
    const hidden = items.length - shown.length;
    const noun = items.every((item) => item.kind === "tool") ? "tool call" : "step";
    return (
      <div className="run">
        {(open || hidden > 0) && (
          <button type="button" className="run-more" onClick={() => setOpen(!open)}>
            <ChevronDown size={13} className={`chevron ${open ? "flipped" : ""}`} />
            {open ? `Show fewer ${noun}s` : `+${hidden} previous ${noun}${hidden === 1 ? "" : "s"}`}
          </button>
        )}
        <ItemList items={shown} permissions={permissions} streaming={streaming} />
      </div>
    );
  },
  (a, b) =>
    a.streaming === b.streaming && a.permissions === b.permissions && sameItems(a.items, b.items),
);

function Runs({
  items,
  permissions,
  background,
  streaming,
}: ItemListProps & { background: ReadonlySet<string> }) {
  return foldRuns(items, background).map((run, i, runs) => {
    const [first] = run;
    const live = streaming && i === runs.length - 1;
    return run.length > 1 ? (
      <ToolRun key={first.id} items={run} permissions={permissions} streaming={live} />
    ) : (
      <ItemView key={first.id} item={first} permissions={permissions} streaming={live} />
    );
  });
}

export function splitTurns(items: Item[]) {
  const turns: Run[] = [];
  for (const item of items) {
    const last = turns.at(-1);
    if (last && item.kind !== "user") last.push(item);
    else turns.push([item]);
  }
  return turns;
}

function staysInView(
  item: Item,
  permissions: PermissionRequest[],
  background: ReadonlySet<string>,
) {
  if (
    item.kind === "bash" ||
    item.kind === "error" ||
    item.kind === "notice" ||
    item.kind === "compaction" ||
    item.kind === "fork"
  ) {
    return true;
  }
  if (item.kind !== "tool") return false;
  return (
    isSpawnCall(item.tool) ||
    isWorkflowCall(item.tool) ||
    background.has(item.tool.toolCallId) ||
    writtenPage(item.tool) !== null ||
    holdsPrompt(item, permissions)
  );
}

export function foldedItems(
  turn: Item[],
  permissions: PermissionRequest[],
  background: ReadonlySet<string>,
) {
  const answer = turn.findLast((item) => item.kind === "assistant");
  return new Set(
    turn
      .filter(
        (item, i) =>
          !(i === 0 && item.kind === "user") &&
          item !== answer &&
          !staysInView(item, permissions, background),
      )
      .map((item) => item.id),
  );
}

export function workedLabel(time: TurnTime | undefined) {
  const ms = time && time.endedAt !== null ? time.endedAt - time.startedAt : null;
  if (time?.stopped) {
    return ms === null ? "You stopped this response" : `You stopped after ${formatDuration(ms)}`;
  }
  return ms === null ? "Worked" : `Worked for ${formatDuration(ms)}`;
}

function* toolsIn(items: Item[]): Generator<ToolState> {
  for (const item of items) {
    if (item.kind !== "tool") continue;
    yield item.tool;
    yield* toolsIn(item.tool.children);
  }
}

export function turnEdits(items: Item[]) {
  const files = new Set<string>();
  let added = 0;
  let removed = 0;
  for (const tool of toolsIn(items)) {
    const stats = editStats(tool);
    if (stats.added + stats.removed === 0) continue;
    files.add(toolFile(tool) ?? tool.toolCallId);
    added += stats.added;
    removed += stats.removed;
  }
  return { files: files.size, added, removed };
}

type TurnProps = {
  items: Run;
  permissions: PermissionRequest[];
  background: ReadonlySet<string>;
  time: TurnTime | undefined;
  running: boolean;
};

const Turn = memo(
  function Turn({ items, permissions, background, time, running }: TurnProps) {
    const [open, setOpen] = useState(false);
    const folded = useMemo(
      () => (running ? new Set<string>() : foldedItems(items, permissions, background)),
      [running, items, permissions, background],
    );
    const fold = useMemo(() => items.findIndex((item) => folded.has(item.id)), [items, folded]);
    const edits = useMemo(() => (fold === -1 ? null : turnEdits(items)), [fold, items]);
    if (fold === -1) {
      return (
        <div className={running ? "turn streaming" : "turn"}>
          <Runs
            items={items}
            permissions={permissions}
            background={background}
            streaming={running}
          />
        </div>
      );
    }
    const after = items.slice(fold);
    return (
      <div className="turn">
        <Runs
          items={items.slice(0, fold)}
          permissions={permissions}
          background={background}
          streaming={false}
        />
        <div className="turn-fold">
          <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>
            {workedLabel(time)}
            <ChevronRight size={13} className={`chevron ${open ? "open" : ""}`} />
          </button>
        </div>
        <Runs
          items={open ? after : after.filter((item) => !folded.has(item.id))}
          permissions={permissions}
          background={background}
          streaming={false}
        />
        {edits && edits.files > 0 && (
          <div className="turn-edits">
            <FileDiff size={13} />
            {edits.files} {edits.files === 1 ? "file" : "files"} changed
            <span className="added">+{edits.added}</span>
            <span className="removed">−{edits.removed}</span>
          </div>
        )}
      </div>
    );
  },
  (a, b) =>
    a.running === b.running &&
    a.permissions === b.permissions &&
    a.background === b.background &&
    a.time === b.time &&
    sameItems(a.items, b.items),
);

export function loosePermissions(items: Item[], permissions: PermissionRequest[]) {
  if (permissions.length === 0) return permissions;
  const known = toolCallIds(items);
  return permissions.filter((r) => !known.has(r.toolCall.toolCallId));
}

export function Timeline({
  items,
  permissions,
  running,
}: {
  items: Item[];
  permissions: PermissionRequest[];
  running: boolean;
}) {
  const commands = useAppState((s) => s.background);
  const times = useAppState((s) => s.turns);
  const background = useMemo(() => new Set(commands.map((c) => c.id)), [commands]);
  const backgroundById = useMemo(
    () => new Map(commands.map((command) => [command.id, command])),
    [commands],
  );
  const prevTurns = useRef<Run[]>([]);
  const turns = useMemo(() => {
    const next = splitTurns(items);
    const prev = prevTurns.current;
    for (let i = 0; i < next.length; i += 1) {
      const prior = prev[i];
      const current = next[i];
      if (prior && current && sameItems(prior, current)) next[i] = prior;
    }
    prevTurns.current = next;
    return next;
  }, [items]);
  return (
    <BackgroundContext.Provider value={backgroundById}>
      {turns.map((turn, i) => (
        <Turn
          key={turn[0].id}
          items={turn}
          permissions={permissions}
          background={background}
          time={times[turn[0].id]}
          running={running && i === turns.length - 1}
        />
      ))}
      {loosePermissions(items, permissions).map((r) => (
        <Permission key={r.requestId} request={r} />
      ))}
    </BackgroundContext.Provider>
  );
}
