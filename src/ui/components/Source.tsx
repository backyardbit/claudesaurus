import { useEffect, useRef } from "react";
import type { Token } from "../syntax";
import type { Request } from "../syntax.worker";
import SyntaxWorker from "../syntax.worker?worker&inline";

let worker: Worker | undefined;
let nextId = 0;
const pending = new Map<number, (ranges: Token[]) => void>();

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

export function Source({
  source,
  language,
  writing,
}: {
  source: string;
  language: string;
  writing: boolean;
}) {
  const code = useRef<HTMLElement>(null);
  useEffect(() => {
    const element = code.current;
    const text = element?.firstChild;
    if (writing || !element || !text || !CSS.highlights) return;
    let id = 0;
    const painted: [Highlight, StaticRange][] = [];
    const clear = () => {
      pending.delete(id);
      for (const [group, range] of painted) group.delete(range);
      painted.length = 0;
    };
    const observer = new IntersectionObserver(
      (entries) => {
        clear();
        if (!entries.at(-1)?.isIntersecting) return;
        id = ++nextId;
        highlight({ id, language, source }, (ranges) => {
          for (const [startOffset, endOffset, color] of ranges) {
            const key = `syntax-${color}`;
            let group = CSS.highlights.get(key);
            if (!group) {
              group = new Highlight();
              CSS.highlights.set(key, group);
            }
            const range = new StaticRange({
              startContainer: text,
              endContainer: text,
              startOffset,
              endOffset,
            });
            group.add(range);
            painted.push([group, range]);
          }
        });
      },
      { root: element.closest(".scroller"), rootMargin: "600px" },
    );
    observer.observe(element);
    return () => {
      observer.disconnect();
      clear();
    };
  }, [language, source, writing]);
  return (
    <code ref={code} className={`language-${language}`}>
      {source}
    </code>
  );
}
