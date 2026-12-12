import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type {
  ProjectChoice,
  ProjectEvent,
  ProjectMessage,
  ProjectSummary,
  ProjectsBridge,
} from "../shared/projects";
import { mergeMessages } from "./rows";

declare global {
  interface Window {
    claudesaurusProjects?: ProjectsBridge;
  }
}

export function projects(): ProjectsBridge {
  const bridge = window.claudesaurusProjects;
  if (!bridge) throw new Error("This page only works inside Claudesaurus.");
  return bridge;
}

export const reasonOf = (error: Error) =>
  error.message.replace(/^Error invoking remote method '[^']+': (?:\w*Error: )?/, "");

export function usePaneFocused() {
  const [focused, setFocused] = useState(false);
  useEffect(() => projects().onFocus(setFocused), []);
  return focused;
}

type Loaded<T> = { data: T | null; error: string | null; loading: boolean };

export function useLoad<T>(key: string | null, load: () => Promise<T>, tick: number): Loaded<T> {
  const [state, setState] = useState<Loaded<T> & { key: string | null }>({
    key: null,
    data: null,
    error: null,
    loading: false,
  });
  const loader = useRef(load);
  loader.current = load;

  // biome-ignore lint/correctness/useExhaustiveDependencies: tick asks for the same key again
  useEffect(() => {
    if (key === null) return;
    let stale = false;
    setState((previous) =>
      previous.key === key
        ? { ...previous, loading: true }
        : { key, data: null, error: null, loading: true },
    );
    loader.current().then(
      (data) => {
        if (!stale) setState({ key, data, error: null, loading: false });
      },
      (error: Error) => {
        if (!stale) {
          setState((previous) => ({
            key,
            data: previous.key === key ? previous.data : null,
            error: reasonOf(error),
            loading: false,
          }));
        }
      },
    );
    return () => {
      stale = true;
    };
  }, [key, tick]);

  return state.key === key ? state : { data: null, error: null, loading: key !== null };
}

function useEarlierPages(projectId: string, firstCursor: string | null) {
  const [earlier, setEarlier] = useState<{
    messages: ProjectMessage[];
    nextCursor: string | null;
  } | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const nextCursor = earlier ? earlier.nextCursor : firstCursor;

  const load = useCallback(() => {
    if (nextCursor === null) return;
    setLoading(true);
    setError(null);
    projects()
      .call("timeline", { projectId, cursor: nextCursor })
      .then(
        (page) =>
          setEarlier((previous) => ({
            messages: [...(previous?.messages ?? []), ...page.messages],
            nextCursor: page.nextCursor,
          })),
        (failure: Error) => setError(reasonOf(failure)),
      )
      .finally(() => setLoading(false));
  }, [projectId, nextCursor]);

  return { messages: earlier?.messages ?? [], hasMore: nextCursor !== null, loading, error, load };
}

export type PendingMessage = {
  clientMessageId: string;
  threadId: string | null;
  body: string;
  createdAt: string;
  problem: string | null;
};

const REFETCH_DELAY_MS = 800;
const POLL_MS = 60_000;

export function useProject(project: ProjectSummary, refresh: number, openThreadId: string | null) {
  const projectId = project.id;
  const [tick, setTick] = useState(0);
  const [live, setLive] = useState(false);
  const [arrived, setArrived] = useState<ProjectMessage[]>([]);
  const [working, setWorking] = useState<Record<string, boolean>>({});
  const [pending, setPending] = useState<PendingMessage[]>([]);
  const refetchTimer = useRef<number | null>(null);

  const refetchSoon = useCallback(() => {
    if (refetchTimer.current !== null) return;
    refetchTimer.current = window.setTimeout(() => {
      refetchTimer.current = null;
      setTick((value) => value + 1);
    }, REFETCH_DELAY_MS);
  }, []);

  useEffect(() => {
    const onEvent = (event: ProjectEvent) => {
      if (event.projectId !== projectId) return;
      if (event.type === "live") {
        setLive(event.live);
        if (event.live) refetchSoon();
      } else if (event.type === "activity") {
        setWorking((previous) => ({
          ...previous,
          [event.sessionId]: event.working,
          ...(event.threadId !== null && { [event.threadId]: event.working }),
        }));
      } else {
        if (event.type === "message") {
          setArrived((previous) => mergeMessages([event.message], previous));
        }
        refetchSoon();
      }
    };
    const unsubscribe = projects().subscribe(onEvent);
    projects().watch(projectId);
    return () => {
      unsubscribe();
      projects().watch(null);
      if (refetchTimer.current !== null) window.clearTimeout(refetchTimer.current);
      refetchTimer.current = null;
    };
  }, [projectId, refetchSoon]);

  useEffect(() => {
    if (live) return;
    const timer = window.setInterval(() => {
      if (document.visibilityState === "visible") setTick((value) => value + 1);
    }, POLL_MS);
    return () => window.clearInterval(timer);
  }, [live]);

  const version = tick + refresh;
  const latest = useLoad(
    `timeline:${projectId}`,
    () => projects().call("timeline", { projectId, cursor: null }),
    version,
  );
  const earlier = useEarlierPages(projectId, latest.data?.nextCursor ?? null);
  const roots = useLoad(
    `roots:${projectId}`,
    () => projects().call("threadRoots", { projectId }),
    version,
  );
  const thread = useLoad(
    openThreadId === null ? null : `thread:${projectId}:${openThreadId}`,
    () => projects().call("thread", { projectId, threadId: openThreadId ?? "" }),
    version,
  );

  const chat = useMemo(
    () =>
      mergeMessages(
        latest.data?.messages ?? [],
        earlier.messages,
        arrived.filter((message) => message.threadId === message.id),
      ).filter((message) => message.inTimeline),
    [latest.data, earlier.messages, arrived],
  );
  const threadMessages = useMemo(
    () =>
      openThreadId === null
        ? []
        : mergeMessages(
            thread.data ?? [],
            arrived.filter((message) => message.threadId === openThreadId),
          ),
    [thread.data, arrived, openThreadId],
  );
  const threads = useMemo(() => {
    const known = new Map((roots.data?.threads ?? []).map((root) => [root.id, root]));
    for (const message of chat)
      if (message.isThread && !known.has(message.id)) known.set(message.id, message);
    return [...known.values()];
  }, [roots.data, chat]);

  const delivered = useMemo(() => {
    const ids = new Set<string>();
    for (const message of [...chat, ...threadMessages]) {
      if (message.clientMessageId !== null) ids.add(message.clientMessageId);
    }
    return ids;
  }, [chat, threadMessages]);
  const waiting = pending.filter((item) => !delivered.has(item.clientMessageId));

  const post = useCallback(
    (item: PendingMessage) => {
      projects()
        .call("send", {
          projectId,
          threadId: item.threadId,
          body: item.body,
          clientMessageId: item.clientMessageId,
        })
        .then(
          (sent) => {
            if (sent.blocked !== null) {
              const problem = `Claude's servers kept the message but did not deliver it (${sent.blocked.replace(/_/g, " ")}).`;
              setPending((previous) =>
                previous.map((other) =>
                  other.clientMessageId === item.clientMessageId ? { ...other, problem } : other,
                ),
              );
            }
            refetchSoon();
          },
          (failure: Error) =>
            setPending((previous) =>
              previous.map((other) =>
                other.clientMessageId === item.clientMessageId
                  ? { ...other, problem: reasonOf(failure) }
                  : other,
              ),
            ),
        );
    },
    [projectId, refetchSoon],
  );

  const send = useCallback(
    (threadId: string | null, body: string) => {
      const item: PendingMessage = {
        clientMessageId: crypto.randomUUID(),
        threadId,
        body,
        createdAt: new Date().toISOString(),
        problem: null,
      };
      setPending((previous) => [...previous, item]);
      post(item);
    },
    [post],
  );
  const retry = useCallback(
    (item: PendingMessage) => {
      setPending((previous) =>
        previous.map((other) =>
          other.clientMessageId === item.clientMessageId ? { ...other, problem: null } : other,
        ),
      );
      post(item);
    },
    [post],
  );
  const discard = useCallback(
    (item: PendingMessage) =>
      setPending((previous) =>
        previous.filter((other) => other.clientMessageId !== item.clientMessageId),
      ),
    [],
  );

  const act = useCallback(
    <T>(request: Promise<T>) =>
      request.then(
        () => {
          refetchSoon();
          return null;
        },
        (failure: Error) => reasonOf(failure),
      ),
    [refetchSoon],
  );
  const actions = useMemo(
    () => ({
      choose: (decisionId: string, choice: ProjectChoice) =>
        act(projects().call("choose", { projectId, decisionId, choice })),
      press: (messageId: string, actionId: string) =>
        act(
          projects().call("press", {
            projectId,
            messageId,
            actionId,
            pressId: crypto.randomUUID(),
          }),
        ),
      resolve: (threadId: string, resolved: boolean) =>
        act(projects().call("updateThread", { projectId, threadId, resolved })),
      rename: (threadId: string, displayName: string) =>
        act(projects().call("updateThread", { projectId, threadId, displayName })),
      markRead: (threadId: string | null, lastReadMessageId: string | null, unread: boolean) =>
        act(projects().call("markRead", { projectId, threadId, lastReadMessageId, unread })),
    }),
    [act, projectId],
  );

  return {
    live,
    working,
    chat,
    chatLoaded: latest.data !== null,
    chatError: latest.error ?? earlier.error,
    earlier,
    threads,
    threadsLoaded: roots.data !== null,
    threadsTruncated: roots.data?.truncated ?? false,
    threadsError: roots.error,
    threadMessages,
    threadLoaded: thread.data !== null,
    threadError: thread.error,
    waiting,
    send,
    retry,
    discard,
    actions,
  };
}

export type ProjectData = ReturnType<typeof useProject>;
