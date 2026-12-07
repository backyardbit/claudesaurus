import {
  ChevronDown,
  ChevronRight,
  CircleAlert,
  FileDiff,
  Info,
  TriangleAlert,
} from "lucide-react";
import { memo, useMemo, useState } from "react";
import { formatDuration } from "../format";
import {
  type Item,
  type PermissionRequest,
  type ToolState,
  type TurnTime,
  useAppState,
} from "../store";
import { foldRuns, type Run } from "../toolRuns";
import { Markdown } from "./Markdown";
import { Permission } from "./Permission";
import {
  BackgroundUpdate,
  isBackgroundUpdate,
  isMessageCall,
  isParentMessage,
  isSpawnCall,
  isSubagentUpdate,
  MessageCall,
  ParentMessage,
  SubagentCard,
  SubagentUpdate,
} from "./Subagents";
import { Thought } from "./Thought";
import { editStats, showsChildren, ToolCall, toolFile, writtenPage } from "./ToolCall";

function NoticeIcon({ severity }: { severity: string }) {
  if (severity === "error") return <CircleAlert size={15} />;
  if (severity === "warning") return <TriangleAlert size={15} />;
  return <Info size={15} />;
}

type ItemListProps = {
  items: Item[];
  permissions: PermissionRequest[];
  streaming: boolean;
};

function ItemList({ items, permissions, streaming }: ItemListProps) {
  return items.map((item, index) => (
    <ItemView
      key={item.id}
      item={item}
      permissions={permissions}
      streaming={streaming && index === items.length - 1}
    />
  ));
}

type ItemViewProps = { item: Item; permissions: PermissionRequest[]; streaming: boolean };

const ItemView = memo(function ItemView({ item, permissions, streaming }: ItemViewProps) {
  switch (item.kind) {
    case "user":
      if (isSubagentUpdate(item.text)) return <SubagentUpdate text={item.text} />;
      if (isBackgroundUpdate(item.text)) return <BackgroundUpdate text={item.text} />;
      if (isParentMessage(item.text)) return <ParentMessage text={item.text} />;
      return (
        <div className="user">
          <div className="bubble">
            {item.images.map((image, index) => (
              <img
                // biome-ignore lint/suspicious/noArrayIndexKey: a message's images never move, and two can share any prefix
                key={index}
                src={`data:${image.mimeType};base64,${image.data}`}
                alt="Attachment"
              />
            ))}
            {item.text}
          </div>
        </div>
      );
    case "assistant":
      return <Markdown text={item.text} streaming={streaming} />;
    case "thought":
      return (
        <Thought
          text={item.text}
          startedAt={item.startedAt}
          endedAt={item.endedAt}
          timed={item.timed}
        />
      );
    case "tool":
      return (
        <div data-tool={item.tool.toolCallId}>
          {isSpawnCall(item.tool) && <SubagentCard tool={item.tool} />}
          {isMessageCall(item.tool) && <MessageCall tool={item.tool} />}
          {!isSpawnCall(item.tool) && !isMessageCall(item.tool) && (
            <ToolCall
              tool={item.tool}
              holdsPrompt={holdsPrompt(item, permissions)}
              renderChildren={(children) => (
                <ItemList items={children} permissions={permissions} streaming={streaming} />
              )}
            />
          )}
          {permissions
            .filter((request) => request.toolCall.toolCallId === item.tool.toolCallId)
            .map((request) => (
              <Permission key={request.requestId} request={request} />
            ))}
        </div>
      );
    case "notice":
      return (
        <div className={`notice ${item.severity}`}>
          <NoticeIcon severity={item.severity} />
          <div>
            <strong>{item.title}</strong>
            {item.description && <div>{item.description}</div>}
          </div>
        </div>
      );
    case "compaction":
      return <CompactionMark status={item.status} summary={item.summary} error={item.error} />;
    default:
      return (
        <div className="notice error">
          <CircleAlert size={15} />
          <div>{item.message}</div>
        </div>
      );
  }
});

function compactionLabel(status: string) {
  if (status === "in_progress") return "Compacting the conversation…";
  if (status === "failed") return "Compaction failed";
  if (status === "cancelled") return "Compaction cancelled";
  return "Conversation compacted";
}

function CompactionMark({
  status,
  summary,
  error,
}: {
  status: string;
  summary: string;
  error: string | null;
}) {
  return (
    <div className={status === "failed" ? "compaction failed" : "compaction"}>
      <div className="compaction-line">{compactionLabel(status)}</div>
      {error && <div className="compaction-line">{error}</div>}
      {summary.trim() !== "" && (
        <details>
          <summary>Summary</summary>
          <div className="compaction-summary">
            <Markdown text={summary} streaming={status === "in_progress"} />
          </div>
        </details>
      )}
    </div>
  );
}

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
  return permissions.some((request) => calls.has(request.toolCall.toolCallId));
}

type ToolRunProps = { items: Run; permissions: PermissionRequest[]; streaming: boolean };

function sameRun(before: ToolRunProps, after: ToolRunProps) {
  return (
    before.streaming === after.streaming &&
    before.permissions === after.permissions &&
    before.items.length === after.items.length &&
    before.items.every((item, index) => item === after.items[index])
  );
}

const ToolRun = memo(function ToolRun({ items, permissions, streaming }: ToolRunProps) {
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
}, sameRun);

type RunsProps = {
  items: Item[];
  permissions: PermissionRequest[];
  background: ReadonlySet<string>;
  streaming: boolean;
};

function Runs({ items, permissions, background, streaming }: RunsProps) {
  return foldRuns(items, background).map((run, index, runs) => {
    const [first] = run;
    const live = streaming && index === runs.length - 1;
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
  if (item.kind === "error" || item.kind === "notice" || item.kind === "compaction") return true;
  if (item.kind !== "tool") return false;
  return (
    isSpawnCall(item.tool) ||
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
  const folded = turn.filter(
    (item, index) =>
      !(index === 0 && item.kind === "user") &&
      item !== answer &&
      !staysInView(item, permissions, background),
  );
  return new Set(folded.map((item) => item.id));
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

function sameTurn(before: TurnProps, after: TurnProps) {
  return (
    before.running === after.running &&
    before.permissions === after.permissions &&
    before.background === after.background &&
    before.time === after.time &&
    before.items.length === after.items.length &&
    before.items.every((item, index) => item === after.items[index])
  );
}

const Turn = memo(function Turn({ items, permissions, background, time, running }: TurnProps) {
  const [open, setOpen] = useState(false);
  const folded = running ? new Set<string>() : foldedItems(items, permissions, background);
  const fold = items.findIndex((item) => folded.has(item.id));
  if (fold === -1) {
    return (
      <Runs items={items} permissions={permissions} background={background} streaming={running} />
    );
  }
  const after = items.slice(fold);
  const edits = turnEdits(items);
  return (
    <>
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
      {edits.files > 0 && (
        <div className="turn-edits">
          <FileDiff size={13} />
          {edits.files} {edits.files === 1 ? "file" : "files"} changed
          <span className="added">+{edits.added}</span>
          <span className="removed">−{edits.removed}</span>
        </div>
      )}
    </>
  );
}, sameTurn);

export function loosePermissions(items: Item[], permissions: PermissionRequest[]) {
  if (permissions.length === 0) return permissions;
  const known = toolCallIds(items);
  return permissions.filter((request) => !known.has(request.toolCall.toolCallId));
}

type TimelineProps = {
  items: Item[];
  permissions: PermissionRequest[];
  running: boolean;
};

export function Timeline({ items, permissions, running }: TimelineProps) {
  const commands = useAppState((state) => state.background);
  const times = useAppState((state) => state.turns);
  const background = useMemo(() => new Set(commands.map((command) => command.id)), [commands]);
  const orphans = loosePermissions(items, permissions);
  return (
    <>
      {splitTurns(items).map((turn, index, turns) => {
        const [first] = turn;
        return (
          <Turn
            key={first.id}
            items={turn}
            permissions={permissions}
            background={background}
            time={times[first.id]}
            running={running && index === turns.length - 1}
          />
        );
      })}
      {orphans.map((request) => (
        <Permission key={request.requestId} request={request} />
      ))}
    </>
  );
}
