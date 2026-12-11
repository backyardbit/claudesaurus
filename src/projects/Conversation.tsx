import { useMemo } from "react";
import type { ProjectMessage } from "../shared/projects";
import { Composer } from "./Composer";
import { useProjectView } from "./context";
import type { PendingMessage } from "./data";
import { ChecklistCard, PendingRow, RowView } from "./Message";
import { buildRows } from "./rows";

export function Problem({ text }: { text: string }) {
  return <div className="problem">{text}</div>;
}

export function Conversation({
  messages,
  waiting,
  inThread,
  working,
  loaded,
  error,
  empty,
  placeholder,
  earlier,
  onSend,
}: {
  messages: ProjectMessage[];
  waiting: PendingMessage[];
  inThread: boolean;
  working: boolean;
  loaded: boolean;
  error: string | null;
  empty: string;
  placeholder: string;
  earlier: { hasMore: boolean; loading: boolean; load: () => void } | null;
  onSend: (body: string) => void;
}) {
  const { rows, checklist } = useMemo(() => buildRows(messages), [messages]);
  const newestFirst = useMemo(() => [...rows].reverse(), [rows]);
  const pendingNewestFirst = [...waiting].reverse();
  return (
    <>
      <div className="scroller scroller-latest">
        {working && (
          <div className="working">
            <span className="working-dots">
              <span />
              <span />
              <span />
            </span>
            Claude is working
          </div>
        )}
        {inThread && checklist && <ChecklistCard checklist={checklist} working={working} />}
        {pendingNewestFirst.map((item) => (
          <PendingRow key={item.clientMessageId} item={item} />
        ))}
        {newestFirst.map((row) => (
          <RowView key={row.id} row={row} inThread={inThread} />
        ))}
        {loaded && rows.length === 0 && waiting.length === 0 && (
          <div className="empty">{empty}</div>
        )}
        {!loaded && !error && <div className="empty">Loading…</div>}
        {earlier?.hasMore && (
          <button
            type="button"
            className="button earlier"
            disabled={earlier.loading}
            onClick={earlier.load}
          >
            {earlier.loading ? "Loading…" : "Show earlier messages"}
          </button>
        )}
        {error && <Problem text={error} />}
      </div>
      <Composer placeholder={placeholder} onSend={onSend} />
    </>
  );
}

export function ProjectChat() {
  const { project, data } = useProjectView();
  return (
    <Conversation
      messages={data.chat}
      waiting={data.waiting.filter((item) => item.threadId === null)}
      inThread={false}
      working={
        project.coordinatorSessionId !== null && data.working[project.coordinatorSessionId] === true
      }
      loaded={data.chatLoaded}
      error={data.chatError}
      empty="No messages yet. Ask for some work and Claude will start a thread for it."
      placeholder={`Message ${project.name}`}
      earlier={data.earlier}
      onSend={(body) => data.send(null, body)}
    />
  );
}
