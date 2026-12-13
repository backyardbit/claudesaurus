import type { PhoneInput } from "../shared/phone";

export function touch(input: PhoneInput, rowHeight: number) {
  if ("x" in input) {
    const x = input.x * innerWidth,
      y = input.y * innerHeight;
    let el = document.elementFromPoint(x, y);
    if (input.scroll) {
      while (
        el &&
        !(el.scrollHeight > el.clientHeight && /auto|scroll/.test(getComputedStyle(el).overflowY))
      )
        el = el.parentElement;
      (el ?? document.querySelector(".scroller"))?.scrollBy({
        top: input.scroll * rowHeight,
        behavior: "instant",
      });
      return;
    }
    const target = el?.closest<HTMLElement>(
      "button,a,input,textarea,label,summary,[role=button],[tabindex]",
    );
    if (!target || target.matches(":disabled")) return;
    target.dispatchEvent(
      new PointerEvent("pointerdown", {
        bubbles: true,
        clientX: x,
        clientY: y,
        pointerType: "touch",
      }),
    );
    target.focus({ preventScroll: true });
    target.dispatchEvent(
      new PointerEvent("pointerup", {
        bubbles: true,
        clientX: x,
        clientY: y,
        pointerType: "touch",
      }),
    );
    target.click();
    return;
  }
  const active = document.activeElement;
  const field =
    active instanceof HTMLTextAreaElement ||
    (active instanceof HTMLInputElement && active.type === "text")
      ? active
      : document.querySelector<HTMLTextAreaElement>(".composer textarea");
  if (!field || field.disabled || field.readOnly) return;
  field.focus({ preventScroll: true });
  if ("key" in input && input.key !== "Backspace") {
    const handled = !field.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: input.key,
        code: input.key,
        bubbles: true,
        cancelable: true,
      }),
    );
    if (!handled && (input.key === "ArrowLeft" || input.key === "ArrowRight")) {
      const pos = field.selectionStart ?? 0;
      const boundaries = Array.from(
        new Intl.Segmenter().segment(field.value),
        (segment) => segment.index,
      );
      const next =
        input.key === "ArrowLeft"
          ? (boundaries.findLast((i) => i < pos) ?? 0)
          : (boundaries.find((i) => i > pos) ?? field.value.length);
      field.setSelectionRange(next, next);
    }
    return;
  }
  let start = field.selectionStart ?? field.value.length;
  const end = field.selectionEnd ?? start;
  if ("key" in input && start === end) {
    const last = Array.from(new Intl.Segmenter().segment(field.value.slice(0, start))).at(-1);
    if (!last) return;
    start = last.index;
  }
  const text = "text" in input ? input.text : "";
  const prototype =
    field instanceof HTMLTextAreaElement
      ? HTMLTextAreaElement.prototype
      : HTMLInputElement.prototype;
  const replace = Object.getOwnPropertyDescriptor(prototype, "value")?.set;
  if (!replace) return;
  replace.call(field, field.value.slice(0, start) + text + field.value.slice(end));
  field.setSelectionRange(start + text.length, start + text.length);
  field.dispatchEvent(
    new InputEvent("input", {
      bubbles: true,
      inputType: text ? "insertText" : "deleteContentBackward",
      data: text,
    }),
  );
  field.scrollTop = field.scrollHeight;
}
