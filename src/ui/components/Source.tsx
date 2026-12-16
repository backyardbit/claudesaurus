import { memo, useEffect, useMemo, useRef } from "react";
import { codeSlices, sliceTokens } from "../codeSlices";
import type { Token } from "../syntax";
import type { Request } from "../syntax.worker";
import SyntaxWorker from "../syntax.worker?worker&inline";

const MAX_CACHE = 256;
const MAX_CACHED_SOURCE = 65_536;
const SCROLL_SETTLE_MS = 80;

type ObserverBucket = {
  observer: IntersectionObserver;
  callbacks: WeakMap<Element, (visible: boolean) => void>;
};

let worker: Worker | undefined;
let nextId = 0;
const pending = new Map<number, (ranges: Token[]) => void>();
const tokenCache = new Map<string, Token[]>();
const observers = new WeakMap<Element | Document, ObserverBucket>();

function readCache(key: string) {
  const hit = tokenCache.get(key);
  if (hit === undefined) return undefined;
  tokenCache.delete(key);
  tokenCache.set(key, hit);
  return hit;
}

function writeCache(key: string, ranges: Token[]) {
  if (tokenCache.has(key)) tokenCache.delete(key);
  else if (tokenCache.size >= MAX_CACHE) {
    const oldest = tokenCache.keys().next().value;
    if (oldest !== undefined) tokenCache.delete(oldest);
  }
  tokenCache.set(key, ranges);
}

function observeVisibility(
  element: Element,
  root: Element | null,
  onChange: (visible: boolean) => void,
) {
  const key: Element | Document = root ?? document;
  let bucket = observers.get(key);
  if (!bucket) {
    const callbacks = new WeakMap<Element, (visible: boolean) => void>();
    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          callbacks.get(entry.target)?.(entry.isIntersecting);
        }
      },
      { root, rootMargin: "600px" },
    );
    bucket = { observer, callbacks };
    observers.set(key, bucket);
  }
  bucket.callbacks.set(element, onChange);
  bucket.observer.observe(element);
  return () => {
    bucket.callbacks.delete(element);
    bucket.observer.unobserve(element);
  };
}

function highlight(request: Request, apply: (ranges: Token[]) => void) {
  if (!worker) {
    worker = new SyntaxWorker();
    worker.onerror = () => {
      pending.clear();
      worker?.terminate();
      worker = undefined;
    };
    worker.onmessage = ({
      data: { id, ranges },
    }: MessageEvent<{ id: number; ranges: Token[] }>) => {
      pending.get(id)?.(ranges);
      pending.delete(id);
    };
  }
  pending.set(request.id, apply);
  worker.postMessage(request);
}

function buildRanges(text: ChildNode, ranges: Token[]) {
  const pairs: [Highlight, StaticRange][] = [];
  for (const [startOffset, endOffset, color] of ranges) {
    const key = `syntax-${color}`;
    let group = CSS.highlights.get(key);
    if (!group) {
      group = new Highlight();
      CSS.highlights.set(key, group);
    }
    pairs.push([
      group,
      new StaticRange({
        startContainer: text,
        endContainer: text,
        startOffset,
        endOffset,
      }),
    ]);
  }
  return pairs;
}

export const Source = memo(function Source({
  source,
  language,
  writing,
}: {
  source: string;
  language: string;
  writing: boolean;
}) {
  const slices = useMemo(() => (writing ? [] : codeSlices(source)), [writing, source]);
  const code = useRef<HTMLElement>(null);
  useEffect(() => {
    const element = code.current;
    if (writing || !element || !source || !CSS.highlights) return;
    const root = element.closest(".scroller");
    const cacheKey = `${language}\0${source}`;
    let id = 0;
    let visible = false;
    let cleanups: (() => void)[] = [];
    let disposed = false;
    let initialized = false;
    let settleTimer: number | null = null;
    let colors: Token[][] | undefined;

    const cancelSettle = () => {
      if (settleTimer !== null) {
        window.clearTimeout(settleTimer);
        settleTimer = null;
      }
    };
    const paint = (parts: Token[][]) => {
      const targets = parts.length === 1 ? [element] : Array.from(element.children);
      cleanups = targets.map((span, index) => {
        let pairs: [Highlight, StaticRange][] = [];
        const clear = () => {
          for (const [group, range] of pairs) group.delete(range);
          pairs = [];
        };
        const update = (near: boolean) => {
          if (!near) return clear();
          if (!span.firstChild || pairs.length) return;
          pairs = buildRanges(span.firstChild, parts[index] ?? []);
          for (const [group, range] of pairs) group.add(range);
        };
        if (span === element) {
          update(true);
          return clear;
        }
        const stop = observeVisibility(span, root, update);
        return () => {
          stop();
          clear();
        };
      });
    };
    const hide = () => {
      cancelSettle();
      pending.delete(id);
      for (const cleanup of cleanups) cleanup();
      cleanups = [];
    };
    const show = () => {
      settleTimer = null;
      if (disposed || !visible) return;
      if (colors) return paint(colors);
      const cached = source.length <= MAX_CACHED_SOURCE ? readCache(cacheKey) : undefined;
      if (cached) {
        colors = sliceTokens(slices, cached);
        return paint(colors);
      }
      id = ++nextId;
      highlight({ id, language, source }, (ranges) => {
        if (source.length <= MAX_CACHED_SOURCE) writeCache(cacheKey, ranges);
        if (disposed || !visible) return;
        colors = sliceTokens(slices, ranges);
        paint(colors);
      });
    };

    const unobserve = observeVisibility(element, root, (isIntersecting) => {
      const first = !initialized;
      initialized = true;
      if (isIntersecting === visible) return;
      visible = isIntersecting;
      if (!visible) {
        hide();
        return;
      }
      if (first) {
        show();
        return;
      }
      cancelSettle();
      settleTimer = window.setTimeout(show, SCROLL_SETTLE_MS);
    });

    return () => {
      disposed = true;
      unobserve();
      hide();
    };
  }, [language, source, writing, slices]);
  return (
    <code ref={code} className={`language-${language}`}>
      {slices.length <= 1
        ? source
        : slices.map(({ offset, text }) => <span key={offset}>{text}</span>)}
    </code>
  );
});
