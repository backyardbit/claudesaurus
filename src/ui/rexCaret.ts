function caretPoint(input: HTMLTextAreaElement) {
  const box = input.getBoundingClientRect();
  if (!input.value) return { x: box.left, y: box.top + box.height / 2 };
  const style = getComputedStyle(input);
  const mirror = document.createElement("div");
  Object.assign(mirror.style, {
    position: "fixed",
    visibility: "hidden",
    left: "0",
    top: "0",
    width: `${box.width}px`,
    padding: style.padding,
    fontFamily: style.fontFamily,
    fontSize: style.fontSize,
    fontWeight: style.fontWeight,
    fontStyle: style.fontStyle,
    lineHeight: style.lineHeight,
    letterSpacing: style.letterSpacing,
    whiteSpace: "pre-wrap",
    overflowWrap: "break-word",
  });
  const text = document.createTextNode(`${input.value}\u200b`);
  mirror.append(text);
  document.body.append(mirror);
  const range = document.createRange();
  range.setStart(
    text,
    input.selectionDirection === "backward" ? input.selectionStart : input.selectionEnd,
  );
  range.collapse(true);
  const rect = range.getBoundingClientRect();
  mirror.remove();
  return {
    x: box.left + rect.left - input.scrollLeft,
    y: Math.max(
      box.top,
      Math.min(box.bottom, box.top + rect.top + rect.height / 2 - input.scrollTop),
    ),
  };
}

export function trackRexCaret(input: HTMLTextAreaElement, report: (x: number, y: number) => void) {
  const root = document.documentElement;
  const dock = input.closest(".dock");
  const layers = [dock, input.closest(".composer")];
  let last = "";
  function measure() {
    if (!input.clientWidth || !innerWidth || !innerHeight) return;
    const { x, y } = caretPoint(input);
    const key = `${x},${y},${innerWidth},${innerHeight}`;
    if (key === last) return;
    last = key;
    const fraction = (v: number) => Math.min(1, Math.max(0, v));
    root.style.setProperty("--caret-x", `${x}px`);
    root.style.setProperty("--caret-y", `${y}px`);
    for (const layer of layers) {
      if (!(layer instanceof HTMLElement)) continue;
      const box = layer.getBoundingClientRect();
      layer.style.setProperty("--local-x", `${x - box.left}px`);
      layer.style.setProperty("--local-y", `${box.bottom - y}px`);
    }
    root.dataset.rexCursor = "";
    report(fraction(x / innerWidth), fraction(y / innerHeight));
  }
  const resize = new ResizeObserver(measure);
  resize.observe(input);
  if (dock) resize.observe(dock);
  window.addEventListener("resize", measure);
  document.addEventListener("selectionchange", measure);
  input.addEventListener("scroll", measure);
  input.addEventListener("input", measure);
  measure();
  return () => {
    resize.disconnect();
    window.removeEventListener("resize", measure);
    document.removeEventListener("selectionchange", measure);
    input.removeEventListener("scroll", measure);
    input.removeEventListener("input", measure);
    for (const layer of layers) {
      if (!(layer instanceof HTMLElement)) continue;
      layer.style.removeProperty("--local-x");
      layer.style.removeProperty("--local-y");
    }
    delete root.dataset.rexCursor;
    root.style.removeProperty("--caret-x");
    root.style.removeProperty("--caret-y");
  };
}
