import { useCallback, useEffect, useSyncExternalStore } from "react";
import type {
  PrBridge,
  PrContext,
  PrHandoffResult,
  PullRequestApi,
  PullRequestMethod,
} from "../../shared/pr";
import { PR_FRAME_REQUEST, PrFrameEventSchema, PrFrameReplySchema } from "../../shared/prFrame";

declare global {
  interface Window {
    claudesaurusPr?: PrBridge;
  }
}

type FrameRequestPayload =
  | { op: "target" }
  | { op: "call"; method: PullRequestMethod; input: Input<PullRequestMethod> }
  | { op: "handoff"; input: Parameters<PrBridge["handoff"]>[0] };

type PendingCall = {
  resolve: (value: PrContext | PrHandoffResult | AnyOutput) => void;
  reject: (error: Error) => void;
};

let frameBridge: PrBridge | null = null;
const targetListeners = new Set<(context: PrContext) => void>();

function createFrameBridge(): PrBridge {
  let nextId = 0;
  const pending = new Map<number, PendingCall>();

  window.addEventListener("message", (event) => {
    if (event.source !== window.parent) return;
    const reply = PrFrameReplySchema.safeParse(event.data);
    if (reply.success) {
      const waiter = pending.get(reply.data.id);
      if (!waiter) return;
      pending.delete(reply.data.id);
      if (reply.data.ok) waiter.resolve(reply.data.value);
      else waiter.reject(new Error(reply.data.error));
      return;
    }
    const pushed = PrFrameEventSchema.safeParse(event.data);
    if (pushed.success && pushed.data.event === "target") {
      for (const listener of targetListeners) listener(pushed.data.context);
    }
  });

  function request<T>(payload: FrameRequestPayload): Promise<T> {
    const id = ++nextId;
    return new Promise((resolve, reject) => {
      pending.set(id, {
        // SAFETY: each call site pairs its own request op/method with the matching response type.
        resolve: resolve as PendingCall["resolve"],
        reject,
      });
      window.parent.postMessage({ channel: PR_FRAME_REQUEST, id, ...payload }, "*");
    });
  }

  return {
    target: () => request<PrContext>({ op: "target" }),
    call: (method, input) => request({ op: "call", method, input }),
    handoff: (input) => request<PrHandoffResult>({ op: "handoff", input }),
    copy: (text) => window.parent.postMessage({ channel: PR_FRAME_REQUEST, op: "copy", text }, "*"),
    quit: () => window.parent.postMessage({ channel: PR_FRAME_REQUEST, op: "quit" }, "*"),
  };
}

export function subscribePrTarget(listener: (context: PrContext) => void) {
  targetListeners.add(listener);
  return () => {
    targetListeners.delete(listener);
  };
}

export function prBridge(): PrBridge {
  if (window.claudesaurusPr) return window.claudesaurusPr;
  if (window !== window.top) {
    if (!frameBridge) frameBridge = createFrameBridge();
    return frameBridge;
  }
  throw new Error("The pull request viewer is not connected to Claudesaurus.");
}

type Input<M extends PullRequestMethod> = Parameters<PullRequestApi[M]>[0];
type Output<M extends PullRequestMethod> = ReturnType<PullRequestApi[M]>;
type AnyOutput = Output<PullRequestMethod>;

export type CommandResult<A> = { _tag: "Success"; value: A } | { _tag: "Failure"; error: string };
export type QueryView<A> = {
  data: A | null;
  error: string | null;
  isPending: boolean;
  refresh: () => void;
};

const failureText = (message: string) =>
  message.replace(/^(Error invoking remote method '[^']+': )?(Error: )?/, "");

export async function callPr<M extends PullRequestMethod>(
  method: M,
  input: Input<M>,
): Promise<CommandResult<Output<M>>> {
  try {
    return { _tag: "Success", value: await prBridge().call(method, input) };
  } catch (error) {
    return { _tag: "Failure", error: failureText(String(error)) };
  }
}

type Entry = {
  generation: number;
  listeners: Set<() => void>;
  read: () => Promise<AnyOutput>;
  snapshot: QueryView<AnyOutput>;
};

const entries = new Map<string, Entry>();
const IDLE: QueryView<never> = { data: null, error: null, isPending: false, refresh: () => {} };

function publish(entry: Entry, change: Partial<QueryView<AnyOutput>>) {
  entry.snapshot = { ...entry.snapshot, ...change };
  for (const listener of entry.listeners) listener();
}

async function load(entry: Entry) {
  const generation = ++entry.generation;
  publish(entry, { isPending: true });
  try {
    const data = await entry.read();
    if (generation === entry.generation) publish(entry, { data, error: null, isPending: false });
  } catch (error) {
    if (generation === entry.generation)
      publish(entry, { error: failureText(String(error)), isPending: false });
  }
}

function entryFor(key: string, read: () => Promise<AnyOutput>) {
  const existing = entries.get(key);
  if (existing) return existing;
  const entry: Entry = {
    generation: 0,
    listeners: new Set(),
    read,
    snapshot: { data: null, error: null, isPending: false, refresh: () => void load(entry) },
  };
  entries.set(key, entry);
  void load(entry);
  return entry;
}

export function usePrQuery<M extends PullRequestMethod>(
  method: M,
  input: Input<M> | null,
): QueryView<Output<M>> {
  const entry =
    input === null
      ? null
      : entryFor(`${method}:${JSON.stringify(input)}`, () => prBridge().call(method, input));
  const subscribe = useCallback(
    (listener: () => void) => {
      if (!entry) return () => {};
      entry.listeners.add(listener);
      return () => entry.listeners.delete(listener);
    },
    [entry],
  );
  const view = useSyncExternalStore(subscribe, () => entry?.snapshot ?? IDLE);
  // SAFETY: entries are keyed by method, so snapshot.data is always that method's output.
  return view as QueryView<Output<M>>;
}

export function refreshAllQueries() {
  for (const entry of entries.values()) void load(entry);
}

export function useRefreshOnFocus(refresh: () => void) {
  useEffect(() => {
    window.addEventListener("focus", refresh);
    return () => window.removeEventListener("focus", refresh);
  }, [refresh]);
}
