import { Ellipsis, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { ProjectMessage } from "../shared/projects";
import { Conversation } from "./Conversation";
import { useProjectView } from "./context";
import { projects } from "./data";
import { StatusBadge } from "./Message";
import { threadSection, threadTitle } from "./threads";

export function threadLink(projectId: string, threadId: string) {
  return `https://claude.ai/code/project/${projectId}?thread=${threadId}`;
}

export function ThreadMenu({ thread }: { thread: ProjectMessage }) {
  const { project, data } = useProjectView();
  const [open, setOpen] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const menu = useRef<HTMLDivElement>(null);
  const resolved = thread.resolvedAt !== null;

  useEffect(() => {
    if (!open) return;
    const close = (event: MouseEvent) => {
      if (event.target instanceof Node && !menu.current?.contains(event.target)) setOpen(false);
    };
    window.addEventListener("mousedown", close);
    return () => window.removeEventListener("mousedown", close);
  }, [open]);

  const run = (action: Promise<string | null>) => {
    setOpen(false);
    action.then(setProblem);
  };
  const rename = () => {
    const name = window.prompt("Rename thread", threadTitle(thread))?.trim();
    if (name) run(data.actions.rename(thread.id, name));
    else setOpen(false);
  };

  return (
    <div className="menu" ref={menu}>
      <button
        type="button"
        className="icon-button"
        title={problem ?? "Thread actions"}
        onClick={(event) => {
          event.stopPropagation();
          setOpen((value) => !value);
        }}
      >
        <Ellipsis size={16} className={problem ? "status-needs" : undefined} />
      </button>
      {open && (
        <div className="menu-items">
          <button
            type="button"
            onClick={() => {
              projects().copy(threadLink(project.id, thread.id));
              setOpen(false);
            }}
          >
            Copy link
          </button>
          <button
            type="button"
            onClick={() => run(data.actions.markRead(thread.id, null, !thread.hasUnread))}
          >
            {thread.hasUnread ? "Mark as read" : "Mark as unread"}
          </button>
          <button type="button" onClick={rename}>
            Rename
          </button>
          <button type="button" onClick={() => run(data.actions.resolve(thread.id, !resolved))}>
            {resolved ? "Reopen" : "Resolve"}
          </button>
        </div>
      )}
    </div>
  );
}

export function ThreadPane({ threadId, onClose }: { threadId: string; onClose: () => void }) {
  const { data, threadsById, now, focused } = useProjectView();
  const thread = threadsById.get(threadId) ?? data.threadMessages.find((m) => m.id === threadId);
  const working = data.working[threadId] === true;
  const { markRead } = data.actions;
  const unread = thread?.hasUnread === true;

  useEffect(() => {
    if (unread && focused) markRead(threadId, null, false);
  }, [unread, focused, threadId, markRead]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      const target = event.target;
      if (target instanceof HTMLTextAreaElement && target.value !== "") return;
      onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  return (
    <>
      <header className="pane-head">
        <span className="pane-title">{thread ? threadTitle(thread) : "Thread"}</span>
        {thread && (
          <StatusBadge
            section={working && thread.resolvedAt === null ? "running" : threadSection(thread, now)}
          />
        )}
        <span className="spacer" />
        {thread && <ThreadMenu thread={thread} />}
        <button type="button" className="icon-button" title="Close thread (Esc)" onClick={onClose}>
          <X size={16} />
        </button>
      </header>
      <Conversation
        messages={data.threadMessages}
        waiting={data.waiting.filter((item) => item.threadId === threadId)}
        inThread
        working={working}
        loaded={data.threadLoaded}
        error={data.threadError}
        empty="Nothing in this thread yet."
        placeholder={thread?.resolvedAt ? "Send a message to reopen it." : "Reply in this thread"}
        earlier={null}
        onSend={(body) => data.send(threadId, body)}
      />
    </>
  );
}
