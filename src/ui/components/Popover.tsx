import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";

type PopoverProps = {
  trigger: (toggle: () => void) => ReactNode;
  children?: ReactNode;
  render?: (close: () => void) => ReactNode;
  align?: "left" | "right";
  onOpen?: () => void;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
};

export function Popover({
  trigger,
  children,
  render,
  align = "left",
  onOpen,
  open: controlled,
  onOpenChange,
}: PopoverProps) {
  const [own, setOwn] = useState(false);
  const open = controlled ?? own;
  const setOpen = onOpenChange ?? setOwn;
  const container = useRef<HTMLDivElement>(null);
  const close = useCallback(() => setOpen(false), [setOpen]);

  useEffect(() => {
    if (!open) return;
    onOpen?.();
    const onPointer = (e: PointerEvent) => {
      if (!(e.target instanceof Node && container.current?.contains(e.target))) close();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.preventDefault();
      e.stopPropagation();
      close();
    };
    window.addEventListener("pointerdown", onPointer);
    window.addEventListener("keydown", onKey, true);
    return () => {
      window.removeEventListener("pointerdown", onPointer);
      window.removeEventListener("keydown", onKey, true);
    };
  }, [open, close, onOpen]);

  return (
    <div className="popover-anchor" ref={container}>
      {trigger(() => setOpen(!open))}
      {open && <div className={`popover ${align}`}>{render ? render(close) : children}</div>}
    </div>
  );
}
