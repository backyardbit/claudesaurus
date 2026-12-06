import { ChevronRight, CircleAlert, Info, TriangleAlert } from "lucide-react";
import { memo, useMemo, useState } from "react";
import { type Item, type PermissionRequest, useAppState } from "../store";
import { foldRuns, type Run, runSummary } from "../toolRuns";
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
import { editStats, showsChildren, ToolCall, toolDetail } from "./ToolCall";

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

type ToolRunProps = { items: Run; permissions: PermissionRequest[]; live: boolean };

function liveDetail(item: Item | undefined) {
  if (item?.kind === "tool") return toolDetail(item.tool);
  return item?.kind === "thought" && item.endedAt === null ? "Thinking…" : "";
}

function sameRun(before: ToolRunProps, after: ToolRunProps) {
  return (
    before.live === after.live &&
    before.permissions === after.permissions &&
    before.items.length === after.items.length &&
    before.items.every((item, index) => item === after.items[index])
  );
}

const ToolRun = memo(function ToolRun({ items, permissions, live }: ToolRunProps) {
  const [open, setOpen] = useState(false);
  const tools = items.flatMap((item) => (item.kind === "tool" ? [item.tool] : []));
  const [only] = tools;
  const detail = live
    ? liveDetail(items.at(-1))
    : only && tools.length === 1
      ? toolDetail(only)
      : "";
  const failed = tools.filter((tool) => tool.status === "failed").length;
  const stats = live ? [] : tools.map(editStats);
  const added = stats.reduce((total, edit) => total + edit.added, 0);
  const removed = stats.reduce((total, edit) => total + edit.removed, 0);
  const shown = open ? items : items.filter((item) => holdsPrompt(item, permissions));
  return (
    <div className="tool">
      <button type="button" className="tool-row run-row" onClick={() => setOpen(!open)}>
        <ChevronRight size={13} className={`chevron ${open ? "open" : ""}`} />
        <span className="run-summary">{runSummary(tools)}</span>
        <span className="tool-detail dim">{detail}</span>
        <span className="tool-meta">
          {failed > 0 && <span className="removed">{failed} failed</span>}
          {added > 0 && <span className="added">+{added}</span>}
          {removed > 0 && <span className="removed">−{removed}</span>}
        </span>
      </button>
      {shown.length > 0 && (
        <div className="nested">
          <ItemList items={shown} permissions={permissions} streaming={false} />
        </div>
      )}
    </div>
  );
}, sameRun);

export function zenItems(items: Item[], background: ReadonlySet<string>) {
  return items.filter(
    (item) =>
      item.kind === "user" ||
      item.kind === "assistant" ||
      item.kind === "error" ||
      item.kind === "compaction" ||
      (item.kind === "tool" && (isSpawnCall(item.tool) || background.has(item.tool.toolCallId))),
  );
}

export function loosePermissions(items: Item[], permissions: PermissionRequest[]) {
  if (permissions.length === 0) return permissions;
  const known = toolCallIds(items);
  return permissions.filter((request) => !known.has(request.toolCall.toolCallId));
}

type TimelineProps = {
  items: Item[];
  permissions: PermissionRequest[];
  running: boolean;
  zen: boolean;
};

export function Timeline({ items, permissions, running, zen }: TimelineProps) {
  const commands = useAppState((state) => state.background);
  const background = useMemo(() => new Set(commands.map((command) => command.id)), [commands]);
  const shown = zen ? zenItems(items, background) : items;
  const streaming = running && shown.at(-1) === items.at(-1);
  const orphans = loosePermissions(shown, permissions);
  return (
    <>
      {foldRuns(shown, background).map((run, index, runs) => {
        const [first] = run;
        const live = streaming && index === runs.length - 1;
        return run.length > 1 ? (
          <ToolRun key={first.id} items={run} permissions={permissions} live={live} />
        ) : (
          <ItemView key={first.id} item={first} permissions={permissions} streaming={live} />
        );
      })}
      {orphans.map((request) => (
        <Permission key={request.requestId} request={request} />
      ))}
    </>
  );
}
