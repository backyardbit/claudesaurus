import fs from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import vm from "node:vm";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

type WheelSent = {
  type: string;
  x: number;
  y: number;
  deltaX: number;
  deltaY: number;
};

type PageInputLike = {
  wheel: (event: {
    x: number;
    y: number;
    deltaX: number;
    deltaY: number;
    precise: boolean;
    mods: { shift: boolean; alt: boolean; ctrl: boolean; super: boolean };
  }) => void;
  pointer: (event: {
    kind: "down" | "up" | "move";
    button: "none" | "left" | "middle" | "right";
    x: number;
    y: number;
    mods: { shift: boolean; alt: boolean; ctrl: boolean; super: boolean };
  }) => void;
  key: (event: {
    kind: "press" | "repeat" | "release";
    key: string;
    text?: string;
    mods: { shift: boolean; alt: boolean; ctrl: boolean; super: boolean };
  }) => void;
  onFramePresented: (scrolled?: boolean | null) => void;
  stop: () => void;
};

type PageInputCtor = new (target: {
  contents: () => { sendInputEvent: (ev: WheelSent) => void };
  scale: () => number;
  viewport: () => { width: number; height: number };
  frameMs: () => number;
  focus: () => undefined;
  cdp: () => Promise<Record<string, never>>;
}) => PageInputLike;

type LoadedModule = {
  exports: Partial<{ PageInput: PageInputCtor }>;
};

const MODS = { shift: false, alt: false, ctrl: false, super: false };

function loadPageInput(): PageInputCtor {
  const req = createRequire(import.meta.url);
  const pixelDir = path.dirname(req.resolve("@zenbu-labs/pixel/package.json"));
  const source = fs.readFileSync(path.join(pixelDir, "dist/web/input.js"), "utf8");
  const mod: LoadedModule = { exports: {} };
  vm.runInThisContext(`(function(exports, require, module) { ${source}\n})`)(
    mod.exports,
    () => ({ clipboard: {}, nativeImage: {} }),
    mod,
  );
  const ctor = mod.exports.PageInput;
  if (!ctor) throw new Error("PageInput export missing from @zenbu-labs/pixel");
  return ctor;
}

function createInput(viewport = { width: 2444, height: 1734 }, scale = 2, frameMs = 8.33) {
  const PageInput = loadPageInput();
  const sent: WheelSent[] = [];
  const input = new PageInput({
    contents: () => ({
      sendInputEvent: (ev: WheelSent) => {
        if (ev.type === "mouseWheel") sent.push(ev);
      },
    }),
    scale: () => scale,
    viewport: () => viewport,
    frameMs: () => frameMs,
    focus: () => undefined,
    cdp: async () => ({}),
  });
  return { input, sent };
}

describe("patched PageInput precise trackpad scrolling", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  test("forwards small trackpad samples before paint but bounds their combined travel", () => {
    const { input, sent } = createInput();
    const move = (deltaY: number) =>
      input.wheel({ x: 800, y: 480, deltaX: 0, deltaY, precise: true, mods: MODS });
    move(-120);
    vi.advanceTimersByTime(8);
    input.onFramePresented(false);
    move(-120);
    expect(sent.map((event) => event.deltaY)).toEqual([60, 60]);
    move(-200);
    expect(sent).toHaveLength(2);
    input.onFramePresented(true);
    expect(sent.map((event) => event.deltaY)).toEqual([60, 60, 100]);
    input.stop();
  });

  test("dispatches normal scroll immediately and caps huge flicks per presented frame", () => {
    const { input, sent } = createInput({ width: 2444, height: 1734 }, 2, 8.33);

    input.wheel({ x: 800, y: 480, deltaX: 0, deltaY: -120, precise: true, mods: MODS });
    expect(sent).toHaveLength(1);
    expect(sent[0]?.deltaY).toBe(60);
    expect(sent[0]?.x).toBe(400);
    expect(sent[0]?.y).toBe(240);

    vi.advanceTimersByTime(8);
    input.onFramePresented(true);

    input.wheel({ x: 800, y: 480, deltaX: 0, deltaY: -1400, precise: true, mods: MODS });
    expect(sent).toHaveLength(2);
    expect(sent[1]?.deltaY).toBe(194);

    input.wheel({ x: 800, y: 480, deltaX: 0, deltaY: -600, precise: true, mods: MODS });
    expect(sent).toHaveLength(2);

    vi.advanceTimersByTime(2);
    input.onFramePresented(false);
    expect(sent).toHaveLength(2);

    input.onFramePresented(true);
    expect(sent).toHaveLength(2);

    vi.advanceTimersByTime(6);
    expect(sent).toHaveLength(3);
    expect(sent[2]?.deltaY).toBe(194);

    input.stop();
  });

  test("reverses direction immediately without draining stale opposite backlog", () => {
    const { input, sent } = createInput({ width: 1800, height: 1440 }, 2, 8.33);

    input.wheel({ x: 600, y: 400, deltaX: 0, deltaY: -2000, precise: true, mods: MODS });
    expect(sent).toHaveLength(1);
    expect(sent[0]?.deltaY).toBe(263);

    input.wheel({ x: 600, y: 400, deltaX: 0, deltaY: 200, precise: true, mods: MODS });
    vi.advanceTimersByTime(8);
    input.onFramePresented(true);
    expect(sent).toHaveLength(2);
    expect(sent[1]?.deltaY).toBe(-100);

    input.stop();
  });

  test("cancels residual scroll backlog on click, key press, or scroll boundary timeout", () => {
    const { input, sent } = createInput({ width: 2444, height: 1734 }, 2, 8.33);

    input.wheel({ x: 800, y: 480, deltaX: 0, deltaY: -2000, precise: true, mods: MODS });
    expect(sent).toHaveLength(1);
    input.pointer({ kind: "down", button: "left", x: 800, y: 480, mods: MODS });
    vi.advanceTimersByTime(20);
    input.onFramePresented(true);
    expect(sent).toHaveLength(1);

    input.wheel({ x: 800, y: 480, deltaX: 0, deltaY: -2000, precise: true, mods: MODS });
    expect(sent).toHaveLength(2);
    input.key({ kind: "press", key: "a", text: "a", mods: MODS });
    vi.advanceTimersByTime(20);
    input.onFramePresented(true);
    expect(sent).toHaveLength(2);

    input.wheel({ x: 800, y: 480, deltaX: 0, deltaY: -2000, precise: true, mods: MODS });
    expect(sent).toHaveLength(3);
    vi.advanceTimersByTime(20);
    expect(sent).toHaveLength(3);

    input.stop();
  });
});
