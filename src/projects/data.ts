import { useCallback, useEffect, useRef, useState } from "react";
import type { ProjectMessage, ProjectsBridge } from "../shared/projects";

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

const reasonOf = (error: Error) =>
  error.message.replace(/^Error invoking remote method '[^']+': (?:\w*Error: )?/, "");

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

type EarlierPages = { projectId: string; messages: ProjectMessage[]; nextCursor: string | null };

export function useTimeline(projectId: string, tick: number) {
  const latest = useLoad(
    `timeline:${projectId}`,
    () => projects().call("timeline", { projectId, cursor: null }),
    tick,
  );
  const [earlier, setEarlier] = useState<EarlierPages | null>(null);
  const [loadingEarlier, setLoadingEarlier] = useState(false);
  const [earlierError, setEarlierError] = useState<string | null>(null);
  const pages = earlier?.projectId === projectId ? earlier : null;
  const nextCursor = pages ? pages.nextCursor : (latest.data?.nextCursor ?? null);

  const seen = new Set<string>();
  const messages = [...(latest.data?.messages ?? []), ...(pages?.messages ?? [])].filter(
    (message) => !seen.has(message.id) && seen.add(message.id),
  );

  const loadEarlier = useCallback(() => {
    if (nextCursor === null) return;
    setLoadingEarlier(true);
    setEarlierError(null);
    projects()
      .call("timeline", { projectId, cursor: nextCursor })
      .then(
        (page) =>
          setEarlier((previous) => ({
            projectId,
            messages: [
              ...(previous?.projectId === projectId ? previous.messages : []),
              ...page.messages,
            ],
            nextCursor: page.nextCursor,
          })),
        (error: Error) => setEarlierError(reasonOf(error)),
      )
      .finally(() => setLoadingEarlier(false));
  }, [projectId, nextCursor]);

  return {
    messages,
    loading: latest.loading,
    error: latest.error ?? earlierError,
    loaded: latest.data !== null,
    hasEarlier: nextCursor !== null,
    loadingEarlier,
    loadEarlier,
  };
}
