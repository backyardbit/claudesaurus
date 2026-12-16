import type { Item, PermissionRequest } from "../store";
import { Permission } from "./Permission";

function line(item: Item, agent: string) {
  switch (item.kind) {
    case "assistant":
      return [agent, item.text];
    case "user":
      return ["You", item.text || `[${item.images.length} image(s)]`];
    case "bash":
      return ["You ran", [item.command, item.result?.status, item.result?.output].join("\n")];
    case "tool":
      return [item.tool.status, item.tool.title];
    case "notice":
      return [item.title, item.description];
    case "compaction":
      return [item.status, item.error || item.summary];
    case "error":
      return ["Error", item.message];
    case "fork":
      return ["Forked", `from ${item.from}`];
    case "thought":
      return ["Thinking", item.text];
  }
}

export function Transcript({
  items,
  agent,
  permissions,
}: {
  items: Item[];
  agent: string;
  permissions: PermissionRequest[];
}) {
  return (
    <>
      <div className="mono dim">Transcript · Tab to return to chat</div>
      {items.map((item) => {
        const [label, text] = line(item, agent);
        return (
          <div
            key={item.id}
            data-prompt={item.kind === "user" ? item.id : undefined}
            className={item.kind === "user" ? "transcript-line user" : "transcript-line"}
          >
            <strong>{label}</strong>
            {"  "}
            {text}
          </div>
        );
      })}
      {permissions.map((request) => (
        <Permission key={request.requestId} request={request} />
      ))}
    </>
  );
}
