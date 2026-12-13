import type { ProjectEvent, ProjectsStatus } from "./projects";

type Reply =
  | { kind: "pr"; id: number; value?: unknown; error?: string }
  | { kind: "disconnected" | "viewerReady" }
  | { kind: "viewer"; event: ProjectEvent | boolean };

declare global {
  interface Window {
    nativeViewer?: (packet: Reply) => void;
  }
}

export function mountViewer() {
  const handler = window.webkit?.messageHandlers?.chat;
  if (!handler || window !== window.top) return;
  const post = <T>(packet: T) => handler.postMessage(JSON.stringify(packet));
  const pending = new Map<
    number,
    { resolve(value: Reply & { kind: "pr" }): void; reject(error: Error): void }
  >();
  const listeners = new Set<(event: ProjectEvent) => void>();
  const focus = new Set<(focused: boolean) => void>();
  let sequence = 0;
  let watched: string | null = null;
  function invoke<T>(operation: string, ...args: unknown[]) {
    return new Promise<T>((resolve, reject) => {
      const id = ++sequence;
      pending.set(id, {
        resolve(value) {
          // SAFETY: the selected host dispatches the matching typed viewer method for this id.
          resolve(value.value as T);
        },
        reject,
      });
      post({ kind: "pr", id, operation, args });
    });
  }
  const notify = (op: string, value: string | null | ProjectsStatus) => {
    void invoke(op, value).catch(() => {});
  };
  const copy = (text: string) => post({ kind: "ui", message: { type: "copy", text } });
  const quit = () => post({ kind: "ui", message: { type: "quit" } });
  window.claudesaurusPr = {
    target: () => invoke("target"),
    call: (method, input) => invoke("call", method, input),
    handoff: (input) => invoke("handoff", input),
    copy,
    quit,
  };
  window.claudesaurusProjects = {
    start: () => invoke("start"),
    call: (method, input) => invoke("call", method, input),
    watch(id) {
      watched = id;
      notify("watch", id);
    },
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    onFocus(listener) {
      focus.add(listener);
      return () => focus.delete(listener);
    },
    report: (status) => notify("report", status),
    open: (url) => notify("open", url),
    copy,
    quit,
  };
  window.nativeViewer = (packet) => {
    if (packet.kind === "pr") {
      const pair = pending.get(packet.id);
      pending.delete(packet.id);
      if (packet.error !== undefined) pair?.reject(new Error(packet.error));
      else pair?.resolve(packet);
    } else if (packet.kind === "viewer") {
      const event = packet.event;
      if (event === true || event === false) {
        for (const f of focus) f(event);
      } else for (const f of listeners) f(event);
    } else if (packet.kind === "disconnected") {
      for (const pair of pending.values()) pair.reject(new Error("Connection interrupted"));
      pending.clear();
    } else if (packet.kind === "viewerReady") {
      post({ kind: "recovered" });
      if (watched) notify("watch", watched);
    }
  };
  post({ kind: "mounted" });
}
