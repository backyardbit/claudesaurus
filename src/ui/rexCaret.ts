type TextInput = HTMLTextAreaElement & {
  createValueRange?: (
    start: number,
    end: number,
  ) => {
    getBoundingClientRect(): DOMRect;
    disconnect(): void;
  };
};

function createMirror() {
  let el: HTMLDivElement | null = null;
  let text: Text | null = null;
  let range: Range | null = null;
  let styled = false;
  let lastWidth = -1;

  return {
    invalidate() {
      styled = false;
    },
    measure(input: HTMLTextAreaElement, width: number, offset: number) {
      if (!el || !text || !range) {
        el = document.createElement("div");
        el.setAttribute("aria-hidden", "true");
        Object.assign(el.style, {
          position: "fixed",
          visibility: "hidden",
          pointerEvents: "none",
          contain: "layout style paint",
          left: "0",
          top: "0",
          whiteSpace: "pre-wrap",
          overflowWrap: "break-word",
        });
        text = document.createTextNode("");
        el.append(text);
        document.body.append(el);
        range = document.createRange();
      }
      if (!styled) {
        const style = getComputedStyle(input);
        Object.assign(el.style, {
          padding: style.padding,
          fontFamily: style.fontFamily,
          fontSize: style.fontSize,
          fontWeight: style.fontWeight,
          fontStyle: style.fontStyle,
          lineHeight: style.lineHeight,
          letterSpacing: style.letterSpacing,
        });
        styled = true;
      }
      if (width !== lastWidth) {
        el.style.width = `${width}px`;
        lastWidth = width;
      }
      text.data = `${input.value}\u200b`;
      range.setStart(text, offset);
      range.collapse(true);
      return range.getBoundingClientRect();
    },
    dispose() {
      el?.remove();
      el = null;
      text = null;
      range = null;
    },
  };
}

function caretPoint(input: TextInput, mirror: ReturnType<typeof createMirror>) {
  const box = input.getBoundingClientRect();
  if (!input.value) return { x: box.left, y: box.top + box.height / 2 };
  const offset =
    input.selectionDirection === "backward" ? input.selectionStart : input.selectionEnd;
  if (
    input.createValueRange &&
    input.value[offset] !== "\n" &&
    !(offset === input.value.length && input.value.endsWith("\n"))
  ) {
    const range = input.createValueRange(offset, offset);
    try {
      const rect = range.getBoundingClientRect();
      if (rect.height > 0) {
        return {
          x: rect.left,
          y: Math.max(box.top, Math.min(box.bottom, rect.top + rect.height / 2)),
        };
      }
    } finally {
      range.disconnect();
    }
  }
  const rect = mirror.measure(input, box.width, offset);
  return {
    x: box.left + rect.left - input.scrollLeft,
    y: Math.max(
      box.top,
      Math.min(box.bottom, box.top + rect.top + rect.height / 2 - input.scrollTop),
    ),
  };
}

const CARET_COALESCE_MS = 50;

export function trackRexCaret(input: HTMLTextAreaElement, report: (x: number, y: number) => void) {
  const dock = input.closest(".dock");
  const mirror = createMirror();
  let last = "";
  let timer: number | null = null;
  let disposed = false;

  function measure() {
    timer = null;
    if (disposed || !input.clientWidth || !innerWidth || !innerHeight) return;
    const { x, y } = caretPoint(input, mirror);
    const key = `${x},${y},${innerWidth},${innerHeight}`;
    if (key === last) return;
    last = key;
    const fraction = (v: number) => Math.min(1, Math.max(0, v));

    report(fraction(x / innerWidth), fraction(y / innerHeight));
  }

  function schedule() {
    if (timer !== null || disposed) return;
    timer = window.setTimeout(measure, CARET_COALESCE_MS);
  }

  function onResize() {
    mirror.invalidate();
    schedule();
  }

  function onSelection() {
    if (document.activeElement === input) schedule();
  }

  const resize = new ResizeObserver(onResize);
  resize.observe(input);
  if (dock) resize.observe(dock);
  window.addEventListener("resize", onResize);
  document.addEventListener("selectionchange", onSelection);
  input.addEventListener("scroll", schedule);
  input.addEventListener("input", schedule);
  measure();
  return () => {
    disposed = true;
    if (timer !== null) window.clearTimeout(timer);
    resize.disconnect();
    window.removeEventListener("resize", onResize);
    document.removeEventListener("selectionchange", onSelection);
    input.removeEventListener("scroll", schedule);
    input.removeEventListener("input", schedule);
    mirror.dispose();
  };
}
