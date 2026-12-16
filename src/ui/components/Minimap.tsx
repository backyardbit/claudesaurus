import { useVirtualizer } from "@tanstack/react-virtual";
import { ChevronDown, ChevronUp, List, Search, X } from "lucide-react";
import { type RefObject, useCallback, useLayoutEffect, useMemo, useRef, useState } from "react";
import ReactMarkdown from "react-markdown";
import { type Item, useAppState } from "../store";
import { isBackgroundUpdate, isParentMessage, isSubagentUpdate } from "./Subagents";

type Prompt = { id: string; text: string; reply: string; index: number };

export function prompts(items: Item[]) {
  const result: Prompt[] = [];
  let turn: Prompt | undefined;
  for (const item of items) {
    if (item.kind === "user") {
      const { id, text, images } = item;
      turn = undefined;
      if (isBackgroundUpdate(text) || isParentMessage(text) || isSubagentUpdate(text)) continue;
      const files = text.match(/\]\(file:\/\//g)?.length ?? 0;
      const labels = [
        images.length && `[${images.length} image${images.length === 1 ? "" : "s"}]`,
        files && `[${files} file${files === 1 ? "" : "s"}]`,
        text,
      ].filter(Boolean);
      turn = { id, text: labels.join(" "), reply: "", index: result.length };
      result.push(turn);
    } else if (turn && item.kind === "assistant" && item.text.trim()) turn.reply = item.text;
  }
  return result;
}

export function markGroups(count: number, height: number) {
  const size = Math.min(count, Math.max(1, Math.floor(height / 6)));
  return Array.from({ length: size }, (_, i) => ({
    start: Math.floor((i * count) / size),
    end: Math.floor(((i + 1) * count) / size),
  }));
}

type Props = {
  scroller: RefObject<HTMLDivElement>;
  column: RefObject<HTMLDivElement>;
  transcript: boolean;
};

export function Minimap(props: Props) {
  const items = useAppState((s) => s.items);
  const entries = useMemo(() => prompts(items), [items]);
  if (entries.length < 3) return null;
  return <Navigator {...props} entries={entries} key={`${props.transcript}-${entries[0]?.id}`} />;
}

function Navigator({ scroller, column, entries }: Props & { entries: Prompt[] }) {
  const root = useRef<HTMLElement>(null);
  const [height, setHeight] = useState(0);
  const [range, setRange] = useState({ current: 0, first: 0, last: 0 });
  const [hover, setHover] = useState<number | null>(null);
  const [open, setOpen] = useState(false);
  const targets = useRef(new Map<string, HTMLElement>());
  const selected = useRef<{ index: number; top: number } | null>(null);
  const count = entries.length;
  const ids = useMemo(() => entries.map((e) => e.id).join(","), [entries]);
  const { current, first, last } = range;
  const groups = useMemo(() => markGroups(count, height - 84), [count, height]);
  const preview = hover === null ? null : entries[hover];
  const previewOffset =
    hover === null
      ? 0
      : ((hover + 0.5) / count - 0.5) * Math.min(16 * count, Math.max(0, height - 84)) + 13;
  const close = useCallback(() => {
    setOpen(false);
    setHover(null);
    scroller.current
      ?.closest(".chat-main")
      ?.querySelector<HTMLTextAreaElement>(".composer textarea")
      ?.focus({ preventScroll: true });
  }, [scroller]);
  const jump = useCallback(
    (index: number) => {
      const view = scroller.current;
      const entry = entries[index];
      const target = entry && targets.current.get(entry.id);
      if (!view || !target) return;
      view.scrollTop += target.getBoundingClientRect().top - view.getBoundingClientRect().top - 16;
      selected.current = { index, top: view.scrollTop };
      setRange((r) => ({ ...r, current: index }));
      close();
    },
    [entries, scroller, close],
  );

  useLayoutEffect(() => {
    const view = scroller.current;
    const content = column.current;
    if (!view || !content) return;
    const nodes = new Map<string, HTMLElement>();
    for (const el of content.querySelectorAll<HTMLElement>("[data-prompt]")) {
      if (el.dataset.prompt) nodes.set(el.dataset.prompt, el);
    }
    targets.current = nodes;
    const anchors = ids.split(",").map((id) => nodes.get(id));
    const refresh = () => {
      const top = view.getBoundingClientRect().top;
      const bottom = top + view.clientHeight;
      const at = (edge: number) => {
        let low = 0,
          high = anchors.length;
        while (low < high) {
          const mid = Math.floor((low + high) / 2);
          if ((anchors[mid]?.getBoundingClientRect().top ?? Infinity) <= edge) low = mid + 1;
          else high = mid;
        }
        return Math.max(0, low - 1);
      };
      if (selected.current?.top !== view.scrollTop) selected.current = null;
      const current =
        selected.current?.index ??
        (view.scrollTop > 0 && view.scrollTop + view.clientHeight >= view.scrollHeight - 1
          ? count - 1
          : at(top + 17));
      const first = at(top + 1);
      const last = at(bottom - 1);
      setRange((previous) =>
        previous.current === current && previous.first === first && previous.last === last
          ? previous
          : { current, first, last },
      );
      setHeight(view.clientHeight);
    };
    refresh();
    const observer = new ResizeObserver(refresh);
    observer.observe(view);
    observer.observe(content);
    view.addEventListener("scroll", refresh);
    return () => {
      observer.disconnect();
      view.removeEventListener("scroll", refresh);
    };
  }, [scroller, column, count, ids]);

  useLayoutEffect(() => {
    const outside = (event: PointerEvent) => {
      if (event.target instanceof Node && !root.current?.contains(event.target)) setOpen(false);
    };
    const key = (e: KeyboardEvent) => {
      if (e.isComposing) return;
      if (e.key === "Escape" && (open || hover !== null)) {
        e.preventDefault();
        e.stopPropagation();
        close();
      } else if (e.ctrlKey && e.shiftKey && !e.altKey && !e.metaKey) {
        if (e.key === "ArrowUp" || e.key === "ArrowDown") {
          e.preventDefault();
          e.stopPropagation();
          jump(current + (e.key === "ArrowUp" ? -1 : 1));
        } else if (e.key.toLowerCase() === "f") {
          e.preventDefault();
          e.stopPropagation();
          setOpen(true);
        }
      }
    };
    window.addEventListener("keydown", key, true);
    window.addEventListener("pointerdown", outside);
    return () => {
      window.removeEventListener("keydown", key, true);
      window.removeEventListener("pointerdown", outside);
    };
  }, [open, hover, current, jump, close]);

  return (
    <nav className="minimap" ref={root} aria-label="Message navigation">
      <div
        className="map-rail"
        onWheel={(e) => {
          if (scroller.current) scroller.current.scrollTop += e.deltaY;
        }}
      >
        <button
          type="button"
          title="Your messages (Ctrl+Shift+F)"
          aria-expanded={open}
          onClick={() => (open ? close() : setOpen(true))}
        >
          <List size={16} />
        </button>
        <button
          type="button"
          title="Previous prompt (Ctrl+Shift+↑)"
          disabled={current === 0}
          onClick={() => jump(current - 1)}
        >
          <ChevronUp size={15} />
        </button>
        <div className="map-marks" onPointerLeave={() => setHover(null)}>
          {groups.map(({ start, end }) => {
            const active = current >= start && current < end;
            const index = active ? current : start;
            const point = (el: HTMLElement, y: number) => {
              const rect = el.getBoundingClientRect();
              return Math.min(
                end - 1,
                start + Math.max(0, Math.floor(((y - rect.top) / rect.height) * (end - start))),
              );
            };
            return (
              <button
                type="button"
                key={start}
                tabIndex={active ? 0 : -1}
                aria-current={active ? "location" : undefined}
                aria-label={`Jump to message ${index + 1}: ${entries[index]?.text.slice(0, 120)}`}
                data-visible={(start <= last && end > first) || undefined}
                onPointerMove={(e) => setHover(point(e.currentTarget, e.clientY))}
                onFocus={() => setHover(index)}
                onBlur={() => setHover(null)}
                onClick={(e) => jump(e.detail ? point(e.currentTarget, e.clientY) : index)}
              >
                <span />
              </button>
            );
          })}
        </div>
        <button
          type="button"
          title="Next prompt (Ctrl+Shift+↓)"
          disabled={current >= count - 1}
          onClick={() => jump(current + 1)}
        >
          <ChevronDown size={15} />
        </button>
      </div>
      {open ? (
        <History entries={entries} current={current} jump={jump} close={close} />
      ) : (
        preview && (
          <div
            className="map-preview"
            style={{
              top: `clamp(0px, calc(50% + ${previewOffset}px - 4rem), max(0px, 100% - 10rem))`,
            }}
          >
            <small>
              You · {preview.index + 1} of {count}
            </small>
            <div>{preview.text.slice(0, 500)}</div>
            {preview.reply && (
              <section>
                <ReactMarkdown
                  allowedElements={["p", "strong", "em", "code", "br"]}
                  unwrapDisallowed
                  components={{ p: ({ children }) => <span>{children} </span> }}
                >
                  {preview.reply.slice(0, 500)}
                </ReactMarkdown>
              </section>
            )}
          </div>
        )
      )}
    </nav>
  );
}

function History({
  entries,
  current,
  jump,
  close,
}: {
  entries: Prompt[];
  current: number;
  jump: (index: number) => void;
  close: () => void;
}) {
  const [query, setQuery] = useState("");
  const search = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const needle = query.trim().toLowerCase();
  const results = useMemo(
    () => (needle ? entries.filter((e) => e.text.toLowerCase().includes(needle)) : entries),
    [entries, needle],
  );
  const [choice, setChoice] = useState(current);
  const rows = useVirtualizer({
    count: results.length,
    getScrollElement: () => list.current,
    estimateSize: () => 40,
    getItemKey: useCallback((index: number) => results[index]?.id ?? index, [results]),
    overscan: 6,
  });
  useLayoutEffect(() => {
    search.current?.focus();
  }, []);
  useLayoutEffect(() => {
    if (results.length)
      rows.scrollToIndex(choice, { align: needle && choice === 0 ? "start" : "auto" });
  }, [rows, choice, needle, results.length]);

  return (
    <div className="map-history">
      <header>
        Your messages <span>{results.length}</span>
        <button type="button" title="Close (Esc)" onClick={close}>
          <X size={15} />
        </button>
      </header>
      <label>
        <Search size={14} />
        <input
          ref={search}
          placeholder="Find a message…"
          aria-label="Find a message"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            setChoice(0);
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter" && results[choice]) jump(results[choice].index);
            if (e.key === "ArrowDown" || e.key === "ArrowUp") {
              e.preventDefault();
              setChoice(
                Math.max(
                  0,
                  Math.min(results.length - 1, choice + (e.key === "ArrowDown" ? 1 : -1)),
                ),
              );
            }
          }}
        />
      </label>
      <div className="map-results" ref={list}>
        {results.length === 0 && <p>No matching messages</p>}
        <div style={{ height: rows.getTotalSize(), position: "relative" }}>
          {rows.getVirtualItems().map(({ index: i, start }) => {
            const entry = results[i];
            if (!entry) return null;
            return (
              <button
                type="button"
                key={entry.id}
                ref={rows.measureElement}
                data-index={i}
                style={{
                  position: "absolute",
                  top: 0,
                  left: 0,
                  transform: `translateY(${start}px)`,
                }}
                data-choice={choice === i || undefined}
                aria-current={entry.index === current ? "location" : undefined}
                onClick={() => jump(entry.index)}
              >
                <span className="mono">{entry.index + 1}</span>
                <span>{entry.text}</span>
              </button>
            );
          })}
        </div>
      </div>
    </div>
  );
}
