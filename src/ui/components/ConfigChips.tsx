import type { SessionConfigOption } from "@agentclientprotocol/sdk";
import { Check, SlidersHorizontal } from "lucide-react";
import type { CSSProperties } from "react";
import { formatTokens } from "../format";
import { useActions, useAppState } from "../store";
import { EffortChip } from "./EffortChip";
import { Popover } from "./Popover";

export type Choice = { value: string; name: string; description: string | null };

export function choices(option: SessionConfigOption): Choice[] {
  if (option.type !== "select") return [];
  return option.options.flatMap((entry) =>
    ("options" in entry ? entry.options : [entry]).map((c) => ({
      value: c.value,
      name: c.name,
      description: c.description ?? null,
    })),
  );
}

export function settingChoices(option: SessionConfigOption) {
  const listed = choices(option);
  const off = listed.find((c) => c.value === "off");
  const on = listed.find((c) => c.value === "on");
  return listed.length === 2 && off && on ? [off, on] : listed;
}

export const modelOptions = (options: SessionConfigOption[]) =>
  options.filter((o) => o.category === "model" && o.type === "select");

export function barConfigOptions(options: SessionConfigOption[]) {
  const models = new Set(modelOptions(options));
  const primary = ["thought_level", "mode"].flatMap((cat) =>
    options.filter((o) => o.category === cat && o.type === "select"),
  );
  const primarySet = new Set(primary);
  return { primary, rest: options.filter((o) => !models.has(o) && !primarySet.has(o)) };
}

type SelectChipProps = {
  option: SessionConfigOption;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
};

export function SelectChip({ option, open, onOpenChange }: SelectChipProps) {
  const actions = useActions();
  const list = choices(option);
  const label =
    option.type !== "select"
      ? option.currentValue
        ? "On"
        : "Off"
      : (list.find((c) => c.value === option.currentValue)?.name ?? option.currentValue);
  return (
    <Popover
      open={open}
      onOpenChange={onOpenChange}
      trigger={(toggle) => (
        <button
          type="button"
          className={option.category === "model" ? "status-button strong" : "status-button"}
          title={option.name}
          onClick={toggle}
        >
          {label}
        </button>
      )}
      render={(close) => (
        <>
          <div className="menu-title">{option.name}</div>
          <div className="menu">
            {list.map((c) => (
              <button
                type="button"
                key={c.value}
                className="menu-item"
                onClick={() => {
                  actions.setConfig(option.id, c.value);
                  close();
                }}
              >
                <span className="menu-check">
                  {option.currentValue === c.value && <Check size={13} />}
                </span>
                <span>
                  <span className="menu-name">{c.name}</span>
                  {c.description && <span className="menu-description">{c.description}</span>}
                </span>
              </button>
            ))}
          </div>
        </>
      )}
    />
  );
}

function MoreSettings({ options }: { options: SessionConfigOption[] }) {
  const actions = useActions();
  return (
    <Popover
      trigger={(toggle) => (
        <button type="button" className="status-button" title="More settings" onClick={toggle}>
          <SlidersHorizontal size={13} />
        </button>
      )}
    >
      <div className="settings">
        {options.map((option) => {
          const items: { key: string; label: string; value: string | boolean }[] =
            option.type === "boolean"
              ? [
                  { key: "false", label: "Off", value: false },
                  { key: "true", label: "On", value: true },
                ]
              : settingChoices(option).map((c) => ({
                  key: c.value,
                  label: c.name,
                  value: c.value,
                }));
          return (
            <div key={option.id} className="setting">
              <div className="setting-name">{option.name}</div>
              <div className={option.type === "boolean" ? "segmented" : "segmented wrap"}>
                {items.map((item) => (
                  <button
                    type="button"
                    key={item.key}
                    className={option.currentValue === item.value ? "active" : ""}
                    onClick={() => actions.setConfig(option.id, item.value)}
                  >
                    {item.label}
                  </button>
                ))}
              </div>
            </div>
          );
        })}
      </div>
    </Popover>
  );
}

export function ConfigChips({ options }: { options: SessionConfigOption[] }) {
  const { primary, rest } = barConfigOptions(options);
  return (
    <>
      {primary.map((o) =>
        o.category === "thought_level" ? (
          <EffortChip key={o.id} option={o} />
        ) : (
          <SelectChip key={o.id} option={o} />
        ),
      )}
      {rest.length > 0 && <MoreSettings options={rest} />}
    </>
  );
}

type ContextStyle = CSSProperties & Record<"--context-color" | "--context-fraction", string>;

export function ContextChip() {
  const usage = useAppState((s) => s.usage);
  const agentName = useAppState((s) => s.agent?.name ?? "the agent");
  const known = usage !== null && usage.size > 0;
  const fraction = known ? Math.min(1, usage.used / usage.size) : null;
  const percent = fraction === null ? null : Math.round(fraction * 100);
  const f = fraction ?? 0;
  const style: ContextStyle = {
    "--context-color": f >= 0.9 ? "var(--red)" : f >= 0.75 ? "var(--yellow)" : "var(--muted)",
    "--context-fraction": String(f),
  };

  return (
    <Popover
      align="right"
      trigger={(toggle) => (
        <button type="button" className="status-button context" style={style} onClick={toggle}>
          <svg className="context-ring" viewBox="0 0 16 16" width={15} height={15} aria-hidden>
            <circle className="context-ring-track" cx={8} cy={8} r={6.25} pathLength={100} />
            {fraction !== null && fraction > 0 && (
              <circle
                className="context-ring-fill"
                cx={8}
                cy={8}
                r={6.25}
                pathLength={100}
                strokeDasharray={`${Math.max(fraction * 100, 2)} 100`}
              />
            )}
          </svg>
          {percent !== null && <span className="context-percent">{percent}%</span>}
        </button>
      )}
    >
      <div className="context-panel" style={style}>
        <div className="context-heading">
          <span>Context window</span>
          {percent !== null && <span className="context-percent-strong">{percent}% full</span>}
        </div>
        <div className="context-meter">
          <div className="context-meter-fill" />
        </div>
        {known ? (
          <div className="context-figures">
            <span>
              <strong>{formatTokens(usage.used)}</strong> used
            </span>
            <span>
              {formatTokens(Math.max(0, usage.size - usage.used))} left of{" "}
              {formatTokens(usage.size)}
            </span>
          </div>
        ) : (
          <div className="context-figures">Shows after {agentName}'s next reply</div>
        )}
      </div>
    </Popover>
  );
}
