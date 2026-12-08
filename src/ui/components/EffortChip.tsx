import type { SessionConfigOption } from "@agentclientprotocol/sdk";
import { type CSSProperties, useCallback, useEffect, useRef, useState } from "react";
import { useActions } from "../store";
import { choices } from "./ConfigChips";
import { Popover } from "./Popover";

const COMMIT_DELAY_MS = 250;
const CONFIRM_TIMEOUT_MS = 3000;
const DEFAULT_VALUE = "default";

export function effortColor(values: string[], index: number) {
  const value = values[index];
  if (value === undefined || value === DEFAULT_VALUE) return null;
  const levels = values.filter((c) => c !== DEFAULT_VALUE);
  const fraction = levels.length > 1 ? levels.indexOf(value) / (levels.length - 1) : 1;
  return `oklch(0.66 0.17 ${Math.round(235 - 210 * fraction)})`;
}

type EffortStyle = CSSProperties & Record<"--effort-color" | "--effort-fraction", string>;
type StopStyle = CSSProperties & Record<"--stop", string>;

export function EffortChip({ option }: { option: SessionConfigOption }) {
  const actions = useActions();
  const levels = choices(option);
  const [dragged, setDragged] = useState<number | null>(null);
  const timer = useRef<number | null>(null);
  const slider = useRef<HTMLInputElement>(null);
  const focusSlider = useCallback(() => slider.current?.focus(), []);

  // biome-ignore lint/correctness/useExhaustiveDependencies: a new option object is the adapter's answer
  useEffect(() => {
    if (timer.current === null) setDragged(null);
  }, [option]);

  useEffect(
    () => () => {
      if (timer.current !== null) window.clearTimeout(timer.current);
    },
    [],
  );

  const index =
    dragged ??
    Math.max(
      0,
      levels.findIndex((l) => l.value === option.currentValue),
    );
  const level = levels[index];
  if (!level) return null;

  const showAdapterValue = () => {
    timer.current = null;
    setDragged(null);
  };

  function move(next: number) {
    setDragged(next);
    if (timer.current !== null) window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => {
      const chosen = levels[next];
      if (!chosen || chosen.value === option.currentValue) return showAdapterValue();
      actions.setConfig(option.id, chosen.value);
      timer.current = window.setTimeout(showAdapterValue, CONFIRM_TIMEOUT_MS);
    }, COMMIT_DELAY_MS);
  }

  const fractionOf = (pos: number) => String(levels.length > 1 ? pos / (levels.length - 1) : 1);
  const style: EffortStyle = {
    "--effort-color":
      effortColor(
        levels.map((l) => l.value),
        index,
      ) ?? "var(--faint)",
    "--effort-fraction": fractionOf(index),
  };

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
          {level.name}
        </button>
      )}
    >
      <div className="effort-panel" style={style}>
        <div className="effort-heading">
          <span>{option.name}</span>
          <span className="effort-name">{level.name}</span>
        </div>
        <div className="effort-slider">
          <div className="effort-rail">
            <div className="effort-fill" />
          </div>
          {levels.map((stop, pos) => {
            const stopStyle: StopStyle = { "--stop": fractionOf(pos) };
            return (
              <span
                key={stop.value}
                className={pos < index ? "effort-dot passed" : "effort-dot"}
                style={stopStyle}
              />
            );
          })}
          <input
            ref={slider}
            type="range"
            min={0}
            max={levels.length - 1}
            step={1}
            value={index}
            aria-label={option.name}
            aria-valuetext={level.name}
            onChange={(e) => move(Number(e.target.value))}
          />
        </div>
      </div>
    </Popover>
  );
}
