import type { SessionConfigOption } from "@agentclientprotocol/sdk";
import {
  type CSSProperties,
  type PointerEvent,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import { useActions } from "../store";
import { choices } from "./ConfigChips";
import { PixelRain } from "./PixelRain";
import { Popover } from "./Popover";

const COMMIT_DELAY_MS = 250;
const CONFIRM_TIMEOUT_MS = 3000;
const DEFAULT_VALUE = "default";

function blend(from: string, to: string, fraction: number) {
  if (fraction === 0) return from;
  if (fraction === 1) return to;
  return `color-mix(in srgb, ${from}, ${to} ${fraction * 100}%)`;
}

export function effortAppearance(values: string[], position: number) {
  const levels = values.filter((value) => value !== DEFAULT_VALUE);
  function stop(index: number) {
    const value = values[index];
    if (!value || value === DEFAULT_VALUE) return { color: "var(--faint)", bars: 0 };
    const fraction = levels.length > 1 ? levels.indexOf(value) / (levels.length - 1) : 1;
    const blue = "var(--blue)";
    const purple = "var(--magenta, #9860fa)";
    const color =
      fraction <= 0.25
        ? blend("var(--green)", blue, fraction * 4)
        : fraction <= 0.75
          ? blend(blue, purple, (fraction - 0.25) * 2)
          : blend(purple, "var(--red)", (fraction - 0.75) * 4);
    return { color, bars: 1 + Math.round(fraction * 4) };
  }
  const lower = Math.floor(position);
  return {
    color: blend(stop(lower).color, stop(lower + 1).color, position - lower),
    bars: stop(Math.round(position)).bars,
  };
}

type EffortStyle = CSSProperties & Record<"--effort-color" | "--effort-fraction", string>;

export function EffortChip({ option }: { option: SessionConfigOption }) {
  const actions = useActions();
  const levels = choices(option);
  const [dragged, setDragged] = useState<number | null>(null);
  const [pointer, setPointer] = useState<number | null>(null);
  const timer = useRef<number | null>(null);
  const slider = useRef<HTMLInputElement>(null);
  const focusSlider = useCallback(() => slider.current?.focus(), []);

  // biome-ignore lint/correctness/useExhaustiveDependencies: a new option object is the adapter's answer
  useEffect(() => {
    if (timer.current !== null) window.clearTimeout(timer.current);
    timer.current = null;
    setDragged(null);
  }, [option]);

  useEffect(
    () => () => {
      if (timer.current !== null) window.clearTimeout(timer.current);
    },
    [],
  );

  const position = Math.min(
    levels.length - 1,
    pointer ??
      dragged ??
      Math.max(
        0,
        levels.findIndex((l) => l.value === option.currentValue),
      ),
  );
  const index = Math.round(position);
  const level = levels[index];
  if (!level) return null;

  const showAdapterValue = () => {
    timer.current = null;
    setDragged(null);
  };

  function move(next: number, immediate = false) {
    setDragged(next);
    if (timer.current !== null) window.clearTimeout(timer.current);
    const commit = () => {
      const chosen = levels[next];
      if (!chosen || chosen.value === option.currentValue) return showAdapterValue();
      actions.setConfig(option.id, chosen.value);
      timer.current = window.setTimeout(showAdapterValue, CONFIRM_TIMEOUT_MS);
    };
    if (immediate) commit();
    else timer.current = window.setTimeout(commit, COMMIT_DELAY_MS);
  }

  function locate(e: PointerEvent<HTMLInputElement>) {
    const rect = e.currentTarget.getBoundingClientRect();
    const ratio = (e.clientX - rect.left - rect.height / 2) / (rect.width - rect.height);
    return Math.min(1, Math.max(0, ratio)) * (levels.length - 1);
  }
  const fraction = levels.length > 1 ? position / (levels.length - 1) : 1;
  const { color, bars } = effortAppearance(
    levels.map((l) => l.value),
    position,
  );
  const style: EffortStyle = { "--effort-color": color, "--effort-fraction": String(fraction) };

  return (
    <Popover
      onOpen={focusSlider}
      trigger={(toggle) => (
        <button
          type="button"
          className="status-button effort"
          title={option.name}
          style={style}
          onClick={toggle}
        >
          <span className="effort-bars" aria-hidden="true">
            {[1, 2, 3, 4, 5].map((n) => (
              <i key={n} style={{ height: 1 + n * 2.5, opacity: n <= bars ? 1 : 0.2 }} />
            ))}
          </span>
          {level.name}
        </button>
      )}
    >
      <div className="effort-panel" style={style}>
        <div className="effort-heading">
          <span>{option.name}</span>
          <span className="effort-name">{level.name}</span>
        </div>
        <div className="effort-slider" data-dragging={pointer !== null}>
          <div className="effort-fill" aria-hidden="true">
            <PixelRain />
          </div>
          <div className="effort-thumb" />
          <input
            ref={slider}
            type="range"
            min={0}
            max={levels.length - 1}
            step={1}
            value={index}
            aria-label={option.name}
            aria-valuetext={level.name}
            onPointerDown={(e) => {
              if (e.button !== 0 || !e.isPrimary) return;
              e.preventDefault();
              e.currentTarget.focus();
              e.currentTarget.setPointerCapture(e.pointerId);
              setPointer(locate(e));
            }}
            onPointerMove={(e) => {
              if (e.currentTarget.hasPointerCapture(e.pointerId)) setPointer(locate(e));
            }}
            onPointerUp={(e) => {
              if (!e.currentTarget.hasPointerCapture(e.pointerId)) return;
              setPointer(null);
              move(Math.round(locate(e)), true);
            }}
            onLostPointerCapture={() => setPointer(null)}
            onChange={(e) => move(Number(e.target.value))}
          />
        </div>
      </div>
    </Popover>
  );
}
