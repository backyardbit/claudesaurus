import { CircleAlert, Info, TriangleAlert } from "lucide-react";
import { memo } from "react";
import type { Item, PermissionRequest } from "../store";
import { Markdown } from "./Markdown";
import { Permission } from "./Permission";
import {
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
import { showsChildren, ToolCall } from "./ToolCall";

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
        <div>
          {isSpawnCall(item.tool) && <SubagentCard tool={item.tool} />}
          {isMessageCall(item.tool) && <MessageCall tool={item.tool} />}
          {!isSpawnCall(item.tool) && !isMessageCall(item.tool) && (
            <ToolCall
              tool={item.tool}
              holdsPrompt={
                showsChildren(item.tool) &&
                permissions.some((request) =>
                  toolCallIds(item.tool.children).has(request.toolCall.toolCallId),
                )
              }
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

export function zenItems(items: Item[]) {
  return items.filter(
    (item) =>
      item.kind === "user" ||
      item.kind === "assistant" ||
      item.kind === "error" ||
      (item.kind === "tool" && isSpawnCall(item.tool)),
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
  const shown = zen ? zenItems(items) : items;
  const streaming = running && shown.at(-1) === items.at(-1);
  const orphans = loosePermissions(shown, permissions);
  return (
    <>
      <ItemList items={shown} permissions={permissions} streaming={streaming} />
      {orphans.map((request) => (
        <Permission key={request.requestId} request={request} />
      ))}
    </>
  );
}
