import { useCallback, useLayoutEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import type { PhoneInput } from "../shared/phone";
import type { PrBridge } from "../shared/pr";
import type { Bridge, MainMessage, PromptImage } from "../shared/protocol";
import { App } from "./App";
import { barConfigOptions, choices, modelOptions } from "./components/ConfigChips";
import { shortPath } from "./format";
import { touch } from "./phone";
import type { Draft, Store } from "./store";

type Open = { kind: "open"; text: string; images: PromptImage[] };
type Packet =
  | { kind: "rexCursor"; enabled: boolean }
  | { kind: "touch"; input: PhoneInput }
  | { kind: "phone"; width: number; rowHeight?: number; fontSize?: number }
  | { kind: "event"; message: MainMessage }
  | { kind: "pr"; id: number; error?: string; value?: unknown }
  | { kind: "send"; text: string; images: PromptImage[]; now: boolean }
  | { kind: "cancel" | "dequeue" }
  | { kind: "config"; id: string; value: string }
  | { kind: "disconnected" }
  | { kind: "restore"; queue: Draft[] }
  | Open;

export type NativeDraft = Open & {
  caret?: (x: number, y: number) => void;
  edit(text: string, images: PromptImage[]): void;
  close(text: string, images: PromptImage[]): void;
};
type Handler = { postMessage(payload: string): void };

declare global {
  interface Window {
    loadVideo?: (
      url: string,
      signal: AbortSignal,
      progress: (percent: number) => void,
    ) => Promise<Blob>;
    nativeChat?: { receive(packet: Packet): boolean };
    webkit?: { messageHandlers?: { chat?: Handler } };
  }
}

export function createNativeBridge(handler: Handler) {
  let sequence = 0;
  const pending = new Map<
    number,
    { resolve: (value: Packet & { kind: "pr" }) => void; reject: (err: Error) => void }
  >();
  const listeners = new Set<(message: MainMessage) => void>();
  const post = <T,>(packet: T) => handler.postMessage(JSON.stringify(packet));
  const bridge: Bridge = {
    send(message) {
      post({ kind: "ui", message });
    },
    subscribe(fn) {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
  };
  function invoke<T>(operation: string, ...args: unknown[]) {
    const id = ++sequence;
    return new Promise<T>((resolve, reject) => {
      pending.set(id, {
        resolve(packet) {
          // SAFETY: the host sends the result of the corresponding typed PrBridge method for this request id.
          resolve(packet.value as T);
        },
        reject,
      });
      post({ kind: "pr", operation, id, args });
    });
  }
  const pr: PrBridge = {
    target: () => invoke("target"),
    call: (method, input) => invoke("call", method, input),
    handoff: (input) => invoke("handoff", input),
    copy: (text) => bridge.send({ type: "copy", text }),
    quit: () => bridge.send({ type: "quit" }),
  };
  window.loadVideo = async (url, signal, progress) => {
    const parts: Uint8Array<ArrayBuffer>[] = [];
    let offset = 0;
    let key: string | null = null;
    while (!signal.aborted) {
      const chunk: { key: string; type: string; size: number; data: string } = await invoke(
        "video",
        url,
        offset,
        key,
      );
      const bytes = Uint8Array.from(atob(chunk.data), (c) => c.charCodeAt(0));
      if (!bytes.length || chunk.size > 128 * 1024 * 1024 || offset + bytes.length > chunk.size)
        throw new Error("Invalid video response");
      parts.push(bytes);
      key = chunk.key;
      offset += bytes.length;
      progress(Math.floor((100 * offset) / chunk.size));
      if (offset === chunk.size) return new Blob(parts, { type: chunk.type });
    }
    throw new Error("Cancelled");
  };
  window.claudesaurusPr = pr;
  const backup = (queue: Draft[]) => post({ kind: "queue", queue });
  return { bridge, Root, handler, listeners, pending, post, backup };
}

function Root({
  store,
  connection,
}: {
  store: Store;
  connection: ReturnType<typeof createNativeBridge>;
}) {
  const { handler, post, listeners, pending } = connection;
  const lastImages = useRef<PromptImage[] | null>(null);
  const reportCaret = useCallback((x: number, y: number) => post({ kind: "caret", x, y }), [post]);
  const [cursor, setCursor] = useState(false);
  const [parked, setParked] = useState(false);
  const [draft, setDraft] = useState<Open | null>(null);
  useLayoutEffect(() => {
    let last = "";
    let replay: MainMessage[] | null = null;
    let recovered: Draft[] | undefined;
    const sync = () => {
      const s = store.getState();
      const options = [
        ...modelOptions(s.configOptions),
        ...barConfigOptions(s.configOptions).primary,
      ];
      const snapshot = JSON.stringify({
        kind: "state",
        phase: s.phase,
        agent: s.agent?.name ?? "Claude",
        cwd: shortPath(s.session?.cwd ?? ""),
        running: s.running,
        queued: s.queue.length,
        suggestion: s.running ? null : s.suggestion,
        review:
          s.queue.some((draft) => draft.recovered) ||
          s.permissions.length > 0 ||
          s.questions.length > 0 ||
          s.phase === "auth" ||
          s.phase === "failed" ||
          s.draft !== null ||
          s.celebration !== null,
        usage: s.usage && s.usage.size > 0 ? Math.round((100 * s.usage.used) / s.usage.size) : null,
        options: options.map((option) => ({
          id: option.id,
          name: option.name,
          current: String(option.currentValue),
          choices: choices(option),
        })),
      });
      if (snapshot !== last) handler.postMessage(snapshot);
      last = snapshot;
    };
    let rowHeight = 18;
    const dirty = () => post({ kind: "dirty" });
    const changes = new MutationObserver(dirty);
    function detach() {
      changes.disconnect();
      document.removeEventListener("scroll", dirty, true);
      document.removeEventListener("load", dirty, true);
      delete document.documentElement.dataset.phone;
      document.documentElement.style.removeProperty("font-size");
    }
    window.nativeChat = {
      receive(packet) {
        switch (packet.kind) {
          case "rexCursor":
            flushSync(() => setCursor(packet.enabled));
            break;
          case "touch":
            if (document.documentElement.dataset.phone)
              flushSync(() => touch(packet.input, rowHeight));
            dirty();
            break;
          case "phone":
            rowHeight = packet.rowHeight ?? 18;
            detach();
            if (packet.width) {
              document.documentElement.dataset.phone = "true";
              if (packet.fontSize) document.documentElement.style.fontSize = `${packet.fontSize}px`;
              document.addEventListener("scroll", dirty, true);
              document.addEventListener("load", dirty, true);
              changes.observe(document.body, {
                subtree: true,
                attributes: true,
                childList: true,
                characterData: true,
              });
              dirty();
            }
            break;
          case "disconnected":
            setCursor(false);
            detach();
            for (const pair of pending.values()) pair.reject(new Error("Chat disconnected"));
            pending.clear();
            replay = [];
            break;
          case "restore":
            recovered = packet.queue;
            replay = [];
            break;
          case "event":
            if (!replay) {
              for (const fn of listeners) fn(packet.message);
              break;
            }
            replay.push(packet.message);
            if (packet.message.type === "background") {
              store.recover(replay, recovered);
              replay = null;
              recovered = undefined;
              post({ kind: "recovered" });
            }
            break;
          case "pr": {
            const pair = pending.get(packet.id);
            pending.delete(packet.id);
            if (packet.error !== undefined) pair?.reject(new Error(packet.error));
            else pair?.resolve(packet);
            break;
          }
          case "open":
            flushSync(() => {
              store.park(false);
              setDraft(packet);
              setParked(false);
            });
            break;
          case "dequeue":
            store.actions.sendQueuedNow(0);
            break;
          case "cancel":
            store.actions.cancel();
            break;
          case "config":
            store.actions.setConfig(packet.id, packet.value);
            break;
          case "send":
            if (
              store.getState().phase !== "ready" ||
              (!packet.text.trim() && !packet.images.length)
            )
              return false;
            store.actions.send(
              { text: packet.text.trim(), images: packet.images },
              { now: packet.now },
            );
            break;
        }
        return true;
      },
    };
    const unsubscribe = store.subscribe(sync);
    post({ kind: "mounted" });
    sync();
    return () => {
      detach();
      unsubscribe();
    };
  }, [store, handler, post, listeners, pending]);
  if (!draft) return null;
  return (
    <App
      parked={parked}
      native={{
        ...draft,
        caret: cursor && !parked ? reportCaret : undefined,
        edit(text, images) {
          post({ kind: "edit", text, images: lastImages.current === images ? undefined : images });
          lastImages.current = images;
        },
        close(text, images) {
          if (document.documentElement.dataset.phone) return;
          for (const video of document.querySelectorAll("video")) video.pause();
          store.park(true);
          setParked(true);
          post({ kind: "closed", text, images });
        },
      }}
    />
  );
}
