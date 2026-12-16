import {
  AlertTriangle,
  ChartNoAxesColumn,
  Check,
  ChevronDown,
  Info,
  RefreshCw,
  X,
} from "lucide-react";
import { memo, useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { z } from "zod";
import { LIMIT_PROVIDER_META, LIMIT_PROVIDERS, type LimitProvider } from "../../shared/limits";
import {
  add,
  type Period,
  PROVIDER_META,
  PROVIDERS,
  type Provider,
  type Spending,
  type Totals,
  totals,
} from "../../shared/spending";
import { useActions, useAppState } from "../store";
import {
  type BarSegment,
  type ChartBucket,
  formatBadgeUsd,
  formatCompactTokens,
  formatCount,
  formatDayLabel,
  formatHourFull,
  formatHourShort,
  formatHourTooltip,
  formatPercent,
  formatUsd,
  ProviderLogo,
  SegmentedBar,
  UsageAreaChart,
} from "./UsageChart";
import { UsageLimitsSkeleton, UsageLimitsView } from "./UsageLimits";
import "./usage.css";

type Metric = "cost" | "tokens" | "limits";
type BreakdownMode = "model" | "time";

const PREFS_KEY = "claudesaurus:usage-preferences:v1";

const PrefsSchema = z.object({
  days: z.union([z.literal(1), z.literal(7), z.literal(30), z.literal(90)]).default(30),
  metric: z.union([z.literal("cost"), z.literal("tokens"), z.literal("limits")]).default("cost"),
  folder: z.boolean().default(false),
  showUsed: z.boolean().default(false),
  hiddenProviders: z
    .array(z.enum(["claude", "codex", "antigravity", "grok", "cursor"]))
    .default([]),
});

type Prefs = z.infer<typeof PrefsSchema>;

const DEFAULT_PREFS: Prefs = {
  days: 30,
  metric: "cost",
  folder: false,
  showUsed: false,
  hiddenProviders: [],
};

function loadPrefs(): Prefs {
  try {
    const raw = window.localStorage.getItem(PREFS_KEY);
    if (!raw) return DEFAULT_PREFS;
    const parsed = PrefsSchema.safeParse(JSON.parse(raw));
    return parsed.success ? parsed.data : DEFAULT_PREFS;
  } catch {
    return DEFAULT_PREFS;
  }
}

function savePrefs(prefs: Prefs) {
  try {
    window.localStorage.setItem(PREFS_KEY, JSON.stringify(prefs));
  } catch {
    return;
  }
}

const PERIOD_OPTIONS: readonly { days: 1 | 7 | 30 | 90; label: string }[] = [
  { days: 1, label: "Past 24h" },
  { days: 7, label: "7 days" },
  { days: 30, label: "30 days" },
  { days: 90, label: "90 days" },
];

const METRIC_OPTIONS: readonly { value: Metric; label: string }[] = [
  { value: "cost", label: "Cost" },
  { value: "tokens", label: "Tokens" },
  { value: "limits", label: "Limits" },
];

const TONE = (pct: number) => `color-mix(in oklab, var(--fg) ${pct}%, var(--bg))`;

const CATEGORY_COLORS = {
  input: TONE(60),
  cacheRead: TONE(30),
  cacheWrite: TONE(72),
  output: TONE(100),
  other: TONE(44),
};

function costCategorySegments(v: Totals): BarSegment[] {
  const unsplit = Math.max(0, v.cost - v.inputCost - v.readCost - v.writeCost - v.outputCost);
  return [
    { label: "Input", value: v.inputCost, color: CATEGORY_COLORS.input },
    { label: "Cache read", value: v.readCost, color: CATEGORY_COLORS.cacheRead },
    { label: "Cache write", value: v.writeCost, color: CATEGORY_COLORS.cacheWrite },
    { label: "Output", value: v.outputCost, color: CATEGORY_COLORS.output },
    { label: "Other", value: unsplit >= 0.005 ? unsplit : 0, color: CATEGORY_COLORS.other },
  ];
}

function tokenCategorySegments(v: Totals): BarSegment[] {
  const thinking = Math.min(v.output, v.reasoning);
  const otherOut = Math.max(0, v.output - thinking);
  return [
    { label: "Input", value: v.input, color: CATEGORY_COLORS.input },
    { label: "Cache read", value: v.read, color: CATEGORY_COLORS.cacheRead },
    { label: "Cache write", value: v.write, color: CATEGORY_COLORS.cacheWrite },
    { label: "Thinking", value: thinking, color: CATEGORY_COLORS.other },
    {
      label: thinking > 0 ? "Other output" : "Output",
      value: otherOut,
      color: CATEGORY_COLORS.output,
    },
  ];
}

function speedSegments(v: Totals): BarSegment[] {
  const standard = Math.max(0, v.cost - v.fastCost - v.ultrafastCost);
  return [
    { label: "Standard", value: standard, color: TONE(34) },
    { label: "Fast", value: v.fastCost, color: TONE(66) },
    { label: "Ultrafast", value: v.ultrafastCost, color: TONE(100) },
  ];
}

function sumRows(rows: { values: Totals }[]): Totals {
  const out = totals();
  for (const row of rows) add(out, row.values);
  return out;
}

function isFullyUnpriced(v: Totals): boolean {
  return v.tokens > 0 && v.unpriced === v.tokens && v.cost === 0;
}

type ModelSummary = {
  key: string;
  provider: Provider;
  model: string;
  values: Totals;
  costShare: number;
  tokenShare: number;
};

type ProviderSummary = {
  provider: Provider;
  values: Totals;
  sessions: number;
  costShare: number;
  tokenShare: number;
};

function useClickOutside(
  ref: React.RefObject<HTMLElement | null>,
  open: boolean,
  onClose: () => void,
) {
  useEffect(() => {
    if (!open) return;
    const onPointerDown = (e: PointerEvent) => {
      const node = e.target;
      if (ref.current && node instanceof Node && !ref.current.contains(node)) {
        onClose();
      }
    };
    window.addEventListener("pointerdown", onPointerDown);
    return () => window.removeEventListener("pointerdown", onPointerDown);
  }, [ref, open, onClose]);
}

function ScopeMenu({
  folder,
  partial,
  onChange,
}: {
  folder: boolean;
  partial: boolean;
  onChange: (folder: boolean) => void;
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useClickOutside(ref, open, () => setOpen(false));
  return (
    <div ref={ref} className="usage-menu-wrap">
      <button
        type="button"
        className="usage-crumb-btn"
        aria-expanded={open}
        aria-haspopup="menu"
        onClick={() => setOpen((v) => !v)}
      >
        <span className="usage-crumb-label">{folder ? "This folder" : "All local"}</span>
        {partial ? (
          <AlertTriangle
            size={13}
            className="usage-warn-icon"
            aria-label="Some local logs could not be read"
          />
        ) : (
          <ChevronDown size={13} className="usage-chevron" aria-hidden="true" />
        )}
      </button>
      {open && (
        <div role="menu" className="usage-popover">
          <button
            type="button"
            role="menuitemcheckbox"
            aria-checked={!folder}
            className="usage-menu-item"
            onClick={() => {
              onChange(false);
              setOpen(false);
            }}
          >
            <span className="usage-check">{!folder && <Check size={13} />}</span>
            <span>All local</span>
          </button>
          <button
            type="button"
            role="menuitemcheckbox"
            aria-checked={folder}
            className="usage-menu-item"
            onClick={() => {
              onChange(true);
              setOpen(false);
            }}
          >
            <span className="usage-check">{folder && <Check size={13} />}</span>
            <span>This folder</span>
          </button>
          {partial && (
            <p className="usage-menu-note">
              Some local logs could not be read. Totals may be partial.
            </p>
          )}
        </div>
      )}
    </div>
  );
}

function ProviderMenu({
  providers,
  hidden,
  onChange,
}: {
  providers: readonly LimitProvider[];
  hidden: Set<LimitProvider>;
  onChange: (next: LimitProvider[]) => void;
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useClickOutside(ref, open, () => setOpen(false));
  const visible = providers.filter((p) => !hidden.has(p));
  const label =
    visible.length === providers.length
      ? "All providers"
      : visible.length === 0
        ? "No providers"
        : visible.length === 1 && visible[0]
          ? LIMIT_PROVIDER_META[visible[0]].label
          : `${visible.length} providers`;
  const allChecked = visible.length === providers.length;
  return (
    <div ref={ref} className="usage-menu-wrap">
      <button
        type="button"
        className="usage-crumb-btn usage-crumb-current"
        aria-expanded={open}
        aria-haspopup="menu"
        onClick={() => setOpen((v) => !v)}
      >
        <span className="usage-crumb-label">{label}</span>
        <ChevronDown size={13} className="usage-chevron" aria-hidden="true" />
      </button>
      {open && (
        <div role="menu" className="usage-popover">
          <button
            type="button"
            role="menuitemcheckbox"
            aria-checked={allChecked}
            className="usage-menu-item"
            onClick={() => {
              const next = new Set(hidden);
              for (const p of providers) {
                if (allChecked) next.add(p);
                else next.delete(p);
              }
              onChange([...next]);
            }}
          >
            <span className="usage-check">{allChecked && <Check size={13} />}</span>
            <span>All providers</span>
          </button>
          <div className="usage-menu-sep" />
          {providers.map((p) => {
            const checked = !hidden.has(p);
            return (
              <button
                key={p}
                type="button"
                role="menuitemcheckbox"
                aria-checked={checked}
                className="usage-menu-item"
                onClick={() => {
                  const next = new Set(hidden);
                  if (checked) next.add(p);
                  else next.delete(p);
                  onChange([...next]);
                }}
              >
                <span className="usage-check">{checked && <Check size={13} />}</span>
                <ProviderLogo provider={p} size={14} />
                <span>{LIMIT_PROVIDER_META[p].label}</span>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

function CompactSelectMenu<T extends string | number>({
  ariaLabel,
  value,
  options,
  onChange,
}: {
  ariaLabel: string;
  value: T;
  options: readonly { value: T; label: string }[];
  onChange: (next: T) => void;
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useClickOutside(ref, open, () => setOpen(false));
  const current = options.find((o) => o.value === value)?.label ?? String(value);
  return (
    <div ref={ref} className="usage-menu-wrap">
      <button
        type="button"
        className="usage-compact-trigger"
        aria-label={ariaLabel}
        aria-expanded={open}
        aria-haspopup="menu"
        onClick={() => setOpen((v) => !v)}
      >
        <span>{current}</span>
        <ChevronDown size={13} className="usage-chevron" aria-hidden="true" />
      </button>
      {open && (
        <div role="menu" className="usage-popover usage-popover-end">
          {options.map((opt) => {
            const active = opt.value === value;
            return (
              <button
                key={String(opt.value)}
                type="button"
                role="menuitemradio"
                aria-checked={active}
                className="usage-menu-item"
                onClick={() => {
                  onChange(opt.value);
                  setOpen(false);
                }}
              >
                <span className="usage-check">{active && <Check size={13} />}</span>
                <span>{opt.label}</span>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

function UsageSkeleton() {
  return (
    <div className="usage-stack" role="status" aria-label="Loading usage">
      <section className="usage-hero">
        <div className="usage-overview">
          <div className="usage-kpi">
            <div className="usage-skel usage-skel-lg" />
            <div className="usage-skel usage-skel-sm" />
          </div>
          {PROVIDERS.map((p) => (
            <div key={p} className="usage-skel-row">
              <div className="usage-skel usage-skel-md" />
              <div className="usage-skel usage-skel-xs" />
            </div>
          ))}
        </div>
        <div className="usage-chart-col">
          <div className="usage-skel usage-skel-title" />
          <div className="usage-skel usage-skel-chart" />
        </div>
      </section>
    </div>
  );
}

function ModelDetailModal({
  model,
  report,
  metric,
  onClose,
}: {
  model: ModelSummary;
  report: Spending;
  metric: "cost" | "tokens";
  onClose: () => void;
}) {
  const hourly = report.days === 1;
  const unpriced = isFullyUnpriced(model.values);
  const meta = PROVIDER_META[model.provider];
  const pricedTokens = model.values.tokens - model.values.unpriced;
  const perMillion =
    pricedTokens > 0 && !unpriced ? (model.values.cost / pricedTokens) * 1e6 : null;
  const totalInput = model.values.input + model.values.read + model.values.write;
  const cacheHit = totalInput > 0 ? model.values.read / totalInput : null;

  const modelBuckets: ChartBucket[] = useMemo(
    () =>
      report.buckets.map((b) => {
        const byProvider = new Map<Provider, Totals>();
        const sum = totals();
        for (const r of b.rows) {
          if (r.provider === model.provider && r.model === model.model) add(sum, r.values);
        }
        byProvider.set(model.provider, sum);
        const key = b.hourStart ?? b.day;
        return {
          key,
          axisLabel: hourly && b.hourStart ? formatHourShort(b.hourStart) : formatDayLabel(b.day),
          tooltipLabel:
            hourly && b.hourStart
              ? formatHourTooltip(b.hourStart, report.untilTime)
              : formatDayLabel(b.day),
          byProvider,
        };
      }),
    [report, model.provider, model.model, hourly],
  );

  const kpis: { label: string; value: string }[] = [
    { label: "Cost", value: unpriced ? "Unpriced" : formatUsd(model.values.cost) },
    { label: "Tokens", value: formatCompactTokens(model.values.tokens) },
  ];
  if (perMillion !== null) {
    kpis.push({ label: "Per 1M tokens", value: formatUsd(perMillion) });
  }
  if (cacheHit !== null) {
    kpis.push({ label: "Cache hit", value: formatPercent(cacheHit) });
  }

  return (
    <div className="usage-modal-backdrop">
      <button
        type="button"
        className="usage-modal-scrim"
        aria-label="Close model details"
        onClick={onClose}
      />
      <div className="usage-modal" role="dialog" aria-modal="true" aria-label={model.model}>
        <div className="usage-modal-head">
          <div className="usage-modal-title-wrap">
            <div className="usage-modal-title">
              <ProviderLogo provider={model.provider} size={20} />
              <h3>{model.model}</h3>
            </div>
            <p className="usage-modal-sub">
              {meta.label}
              {!unpriced && ` · ${formatPercent(model.costShare)} of cost`}
            </p>
          </div>
          <button
            type="button"
            className="usage-icon-btn"
            aria-label="Close model details"
            onClick={onClose}
          >
            <X size={15} />
          </button>
        </div>
        <div className="usage-modal-body">
          <dl className="usage-modal-kpis">
            {kpis.map((k) => (
              <div key={k.label} className="usage-modal-kpi">
                <dt>{k.label}</dt>
                <dd>{k.value}</dd>
              </div>
            ))}
          </dl>
          <UsageAreaChart
            buckets={modelBuckets}
            providers={[model.provider]}
            metric={unpriced ? "tokens" : metric}
          />
          <div className="usage-modal-bars">
            {!unpriced && (
              <SegmentedBar
                label="Cost by type"
                segments={costCategorySegments(model.values)}
                format={formatUsd}
              />
            )}
            <SegmentedBar
              label="Tokens by type"
              segments={tokenCategorySegments(model.values)}
              format={formatCompactTokens}
            />
            {model.values.fastCost + model.values.ultrafastCost > 0 && (
              <SegmentedBar
                label="Cost by speed"
                segments={speedSegments(model.values)}
                format={formatUsd}
                aside={
                  <span className="usage-bar-aside">
                    Premium <span>{formatUsd(model.values.speedPremium)}</span>
                  </span>
                }
              />
            )}
          </div>
          {model.values.unpriced > 0 && (
            <p className="usage-modal-foot">
              {formatCompactTokens(model.values.unpriced)}{" "}
              {Math.round(model.values.unpriced) === 1
                ? "token has no known price"
                : "tokens have no known price"}
            </p>
          )}
        </div>
      </div>
    </div>
  );
}

const UsageBody = memo(function UsageBody({
  report,
  metric,
  hiddenProviders,
  dimming,
  onSelectModel,
}: {
  report: Spending;
  metric: "cost" | "tokens";
  hiddenProviders: Set<Provider>;
  dimming: boolean;
  onSelectModel: (modelKey: string) => void;
}) {
  const [breakdown, setBreakdown] = useState<BreakdownMode>("model");
  const hourly = report.days === 1;

  const computed = useMemo(() => {
    const total = totals();
    const byProvider = new Map<Provider, Totals>();
    const byModel = new Map<string, { provider: Provider; model: string; values: Totals }>();
    const chartBuckets: ChartBucket[] = [];
    const timeRows: {
      key: string;
      label: string;
      total: Totals;
      byProvider: Map<Provider, Totals>;
    }[] = [];

    const firstHour = report.buckets[0]?.hourStart;
    const lastHour = report.buckets.at(-1)?.hourStart;
    const sameEdgeHour =
      hourly &&
      firstHour !== undefined &&
      lastHour !== undefined &&
      firstHour !== lastHour &&
      formatHourShort(firstHour) === formatHourShort(lastHour);

    for (const bucket of report.buckets) {
      const bTotal = totals();
      const bMap = new Map<Provider, Totals>();
      for (const row of bucket.rows) {
        if (hiddenProviders.has(row.provider)) continue;
        add(total, row.values);
        add(bTotal, row.values);
        let pTotals = byProvider.get(row.provider);
        if (!pTotals) {
          pTotals = totals();
          byProvider.set(row.provider, pTotals);
        }
        add(pTotals, row.values);

        let bp = bMap.get(row.provider);
        if (!bp) {
          bp = totals();
          bMap.set(row.provider, bp);
        }
        add(bp, row.values);

        const mKey = `${row.provider}:${row.model}`;
        let mEntry = byModel.get(mKey);
        if (!mEntry) {
          mEntry = { provider: row.provider, model: row.model, values: totals() };
          byModel.set(mKey, mEntry);
        }
        add(mEntry.values, row.values);
      }
      const key = bucket.hourStart ?? bucket.day;
      const isEdge =
        sameEdgeHour && (bucket.hourStart === firstHour || bucket.hourStart === lastHour);
      const timeLabel =
        hourly && bucket.hourStart
          ? isEdge
            ? formatHourFull(bucket.hourStart)
            : formatHourShort(bucket.hourStart)
          : formatDayLabel(bucket.day);
      chartBuckets.push({
        key,
        axisLabel:
          hourly && bucket.hourStart
            ? formatHourShort(bucket.hourStart)
            : formatDayLabel(bucket.day),
        tooltipLabel:
          hourly && bucket.hourStart
            ? formatHourTooltip(bucket.hourStart, report.untilTime)
            : formatDayLabel(bucket.day),
        byProvider: bMap,
      });
      if (bTotal.tokens > 0 || bTotal.cost > 0) {
        timeRows.push({ key, label: timeLabel, total: bTotal, byProvider: bMap });
      }
    }

    const sessionMap = new Map<Provider, number>();
    let totalSessions = 0;
    for (const ps of report.providerSessions) {
      if (hiddenProviders.has(ps.provider)) continue;
      sessionMap.set(ps.provider, ps.sessions);
      totalSessions += ps.sessions;
    }

    const activeProviders = PROVIDERS.filter((p) => {
      const v = byProvider.get(p);
      return v !== undefined && (v.tokens > 0 || v.cost > 0);
    });
    const providerList: ProviderSummary[] = activeProviders
      .map((p) => {
        const values = byProvider.get(p) ?? totals();
        return {
          provider: p,
          values,
          sessions: sessionMap.get(p) ?? 0,
          costShare: total.cost > 0 ? values.cost / total.cost : 0,
          tokenShare: total.tokens > 0 ? values.tokens / total.tokens : 0,
        };
      })
      .sort((a, b) =>
        metric === "tokens"
          ? b.values.tokens - a.values.tokens
          : b.values.cost - a.values.cost || b.values.tokens - a.values.tokens,
      );

    const models: ModelSummary[] = [...byModel.entries()]
      .map(([key, item]) => ({
        key,
        provider: item.provider,
        model: item.model,
        values: item.values,
        costShare: total.cost > 0 ? item.values.cost / total.cost : 0,
        tokenShare: total.tokens > 0 ? item.values.tokens / total.tokens : 0,
      }))
      .sort((a, b) =>
        metric === "tokens"
          ? b.values.tokens - a.values.tokens || b.values.cost - a.values.cost
          : b.values.cost - a.values.cost || b.values.tokens - a.values.tokens,
      );

    const maxModelVal = models.reduce(
      (max, m) => Math.max(max, metric === "tokens" ? m.values.tokens : m.values.cost),
      0,
    );

    return {
      total,
      totalSessions,
      activeProviders,
      providerList,
      models,
      maxModelVal,
      chartBuckets,
      timeRows: timeRows.toReversed(),
    };
  }, [report, hiddenProviders, metric, hourly]);

  const unpricedShare =
    computed.total.records > 0 ? computed.total.unpricedRecords / computed.total.records : 0;
  const chartTitle = hourly
    ? metric === "tokens"
      ? "Hourly processed tokens"
      : "Hourly cost"
    : metric === "tokens"
      ? "Daily processed tokens"
      : "Daily cost";

  return (
    <div className="usage-stack" aria-busy={dimming}>
      {report.partial && (
        <p className="usage-alert" role="alert">
          Some local logs could not be read; usage may be incomplete.
        </p>
      )}
      <section className="usage-hero">
        <div className="usage-overview">
          <div className="usage-kpi">
            <p className={`usage-total${dimming ? " usage-dimming" : ""}`}>
              {metric === "cost"
                ? formatUsd(computed.total.cost)
                : formatCompactTokens(computed.total.tokens)}
            </p>
            <p className="usage-subtitle">
              <span className={dimming ? "usage-dimming" : undefined}>
                {formatCount(computed.totalSessions)}{" "}
                {computed.totalSessions === 1 ? "session" : "sessions"}
              </span>
              {metric === "cost" && <span> · API estimate</span>}
              {metric === "cost" && unpricedShare > 0 && (
                <span
                  className="usage-info-icon"
                  title={`API estimate excludes ${formatPercent(unpricedShare)} unpriced records.`}
                >
                  <Info size={12} aria-hidden="true" />
                </span>
              )}
            </p>
          </div>
          {computed.providerList.map((item) => {
            const meta = PROVIDER_META[item.provider];
            const share = metric === "cost" ? item.costShare : item.tokenShare;
            return (
              <div key={item.provider} className="usage-provider-item">
                <dl className="usage-provider-top">
                  <dt>
                    <span
                      className="usage-dot"
                      style={{ backgroundColor: meta.color }}
                      aria-hidden="true"
                    />
                    <ProviderLogo provider={item.provider} size={16} />
                    <span className="usage-provider-name-wrap">
                      <span className="usage-provider-name">{meta.label}</span>
                      <span className={`usage-provider-sessions${dimming ? " usage-dimming" : ""}`}>
                        {formatCount(item.sessions)} {item.sessions === 1 ? "session" : "sessions"}
                      </span>
                    </span>
                  </dt>
                  <dd className={dimming ? "usage-dimming" : undefined}>
                    {metric === "cost"
                      ? formatUsd(item.values.cost)
                      : formatCompactTokens(item.values.tokens)}
                  </dd>
                </dl>
                <p className={`usage-provider-sub${dimming ? " usage-dimming" : ""}`}>
                  {metric === "cost"
                    ? `${formatPercent(share)} of cost · ${formatCompactTokens(item.values.tokens)} ${Math.round(item.values.tokens) === 1 ? "token" : "tokens"}`
                    : `${formatPercent(share)} of tokens · ${formatUsd(item.values.cost)}`}
                </p>
              </div>
            );
          })}
        </div>
        <div className="usage-chart-col">
          <h2 className="usage-section-title">{chartTitle}</h2>
          <UsageAreaChart
            buckets={computed.chartBuckets}
            providers={computed.activeProviders}
            metric={metric}
            loading={dimming}
          />
        </div>
      </section>

      <section className="usage-section">
        <h2 className="usage-section-title">Totals</h2>
        <dl className="usage-totals-grid">
          {[
            ["Processed tokens", formatCompactTokens(computed.total.tokens)],
            ["Cached input", formatCompactTokens(computed.total.read)],
            ["Uncached input", formatCompactTokens(computed.total.input)],
            ["Output", formatCompactTokens(computed.total.output)],
            ["Cache savings", formatUsd(computed.total.savings)],
          ].map(([label, value]) => (
            <div key={label} className="usage-total-cell">
              <dt>{label}</dt>
              <dd className={dimming ? "usage-dimming" : undefined}>{value}</dd>
            </div>
          ))}
        </dl>
      </section>

      {computed.total.tokens > 0 && (
        <section className={`usage-bars-grid${dimming ? " usage-dimming" : ""}`}>
          {metric === "tokens" ? (
            <SegmentedBar
              label="Tokens by type"
              segments={tokenCategorySegments(computed.total)}
              format={formatCompactTokens}
            />
          ) : (
            <>
              <SegmentedBar
                label="Cost by type"
                segments={costCategorySegments(computed.total)}
                format={formatUsd}
              />
              {computed.total.fastCost + computed.total.ultrafastCost > 0 && (
                <SegmentedBar
                  label="Cost by speed"
                  segments={speedSegments(computed.total)}
                  format={formatUsd}
                  aside={
                    <span className="usage-bar-aside">
                      Premium <span>{formatUsd(computed.total.speedPremium)}</span>
                    </span>
                  }
                />
              )}
            </>
          )}
        </section>
      )}

      <section className="usage-section">
        <div className="usage-breakdown-head">
          <h2 className="usage-section-title">Breakdown</h2>
          <fieldset className="usage-segmented" aria-label="Usage breakdown">
            <button
              type="button"
              aria-pressed={breakdown === "model"}
              onClick={() => setBreakdown("model")}
            >
              Model
            </button>
            <button
              type="button"
              aria-pressed={breakdown === "time"}
              onClick={() => setBreakdown("time")}
            >
              {hourly ? "Hour" : "Day"}
            </button>
          </fieldset>
        </div>
        {breakdown === "model" ? (
          <table className="usage-table">
            <thead>
              <tr>
                <th className="usage-col-rank">#</th>
                <th className="usage-col-model">Model</th>
                <th>Cost</th>
                <th className="usage-col-share">Share</th>
                <th className="usage-col-tokens">Tokens</th>
              </tr>
            </thead>
            <tbody>
              {computed.models.length === 0 ? (
                <tr>
                  <td colSpan={5} className="usage-empty-cell">
                    No activity in this window.
                  </td>
                </tr>
              ) : (
                computed.models.map((item, idx) => {
                  const val = metric === "tokens" ? item.values.tokens : item.values.cost;
                  const showBar = val > 0 && computed.maxModelVal > 0;
                  const unpriced = isFullyUnpriced(item.values);
                  const share =
                    metric === "tokens" ? item.tokenShare : unpriced ? null : item.costShare;
                  return (
                    <tr key={item.key} className="usage-model-row">
                      <td className="usage-col-rank">{idx + 1}</td>
                      <td className="usage-col-model">
                        <button
                          type="button"
                          className="usage-model-btn"
                          onClick={() => onSelectModel(item.key)}
                        >
                          <ProviderLogo provider={item.provider} size={14} />
                          <span>{item.model}</span>
                        </button>
                        {showBar && (
                          <div
                            className={`usage-model-bar${dimming ? " usage-dimming" : ""}`}
                            aria-hidden="true"
                          >
                            <div
                              style={{
                                width: `max(0.5rem, ${(val / computed.maxModelVal) * 100}%)`,
                                backgroundColor: PROVIDER_META[item.provider].color,
                              }}
                            />
                          </div>
                        )}
                      </td>
                      <td className={`usage-col-cost${dimming ? " usage-dimming" : ""}`}>
                        {unpriced ? (
                          <span className="usage-muted-text">Unpriced</span>
                        ) : (
                          formatUsd(item.values.cost)
                        )}
                      </td>
                      <td className={`usage-col-share${dimming ? " usage-dimming" : ""}`}>
                        {share === null ? "" : formatPercent(share)}
                      </td>
                      <td
                        className={`usage-col-tokens${dimming ? " usage-dimming" : ""}`}
                        title={item.values.tokens.toLocaleString()}
                      >
                        {formatCompactTokens(item.values.tokens)}
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        ) : (
          <section className="usage-table-scroll" aria-label="Usage breakdown by time">
            <table className="usage-table usage-time-table">
              <thead>
                <tr>
                  <th className="usage-col-time">{hourly ? "Hour" : "Day"}</th>
                  {computed.activeProviders.map((p) => (
                    <th key={p}>{PROVIDER_META[p].label}</th>
                  ))}
                  <th>Total</th>
                  <th className="usage-col-tokens">Tokens</th>
                </tr>
              </thead>
              <tbody>
                {computed.timeRows.length === 0 ? (
                  <tr>
                    <td colSpan={computed.activeProviders.length + 3} className="usage-empty-cell">
                      No activity in this window.
                    </td>
                  </tr>
                ) : (
                  computed.timeRows.map((row) => (
                    <tr key={row.key}>
                      <td className="usage-col-time">{row.label}</td>
                      {computed.activeProviders.map((p) => (
                        <td key={p} className={dimming ? "usage-dimming" : undefined}>
                          {formatUsd(row.byProvider.get(p)?.cost ?? 0)}
                        </td>
                      ))}
                      <td className={`usage-col-cost${dimming ? " usage-dimming" : ""}`}>
                        {formatUsd(row.total.cost)}
                      </td>
                      <td
                        className={`usage-col-tokens${dimming ? " usage-dimming" : ""}`}
                        title={row.total.tokens.toLocaleString()}
                      >
                        {formatCompactTokens(row.total.tokens)}
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </section>
        )}
      </section>
    </div>
  );
});

export function Usage() {
  const actions = useActions();
  const open = useAppState((s) => s.showUsage);
  const today = useAppState((s) => s.today);
  const report = useAppState((s) => s.report);
  const limitsReport = useAppState((s) => s.limits);
  const running = useAppState((s) => s.running);
  const scroll = useRef<HTMLDivElement>(null);
  const dialog = useRef<HTMLDialogElement>(null);

  const [prefs, setPrefs] = useState<Prefs>(loadPrefs);
  const [selectedModelKey, setSelectedModelKey] = useState<string | null>(null);
  const [manualRefresh, setManualRefresh] = useState(false);
  const [manualLimitsRefresh, setManualLimitsRefresh] = useState(false);
  const [keptReport, setKeptReport] = useState<Spending | null>(null);
  const [now, setNow] = useState(() => Date.now());

  const updatePrefs = (patch: Partial<Prefs>) => {
    setPrefs((prev) => {
      const next = { ...prev, ...patch };
      savePrefs(next);
      return next;
    });
  };

  const hiddenLimitSet = useMemo(
    () => new Set<LimitProvider>(prefs.hiddenProviders),
    [prefs.hiddenProviders],
  );
  const hiddenSpendingSet = useMemo(
    () => new Set<Provider>(PROVIDERS.filter((p) => hiddenLimitSet.has(p))),
    [hiddenLimitSet],
  );
  const days: Period = prefs.days;
  const folder = prefs.folder;
  const metric = prefs.metric;
  const isLimits = metric === "limits";

  useEffect(() => {
    if (report && report.days === days && report.folder === folder) {
      setKeptReport(report);
      if (!report.refreshing) setManualRefresh(false);
    }
  }, [report, days, folder]);

  useEffect(() => {
    if (limitsReport && !limitsReport.refreshing) {
      setManualLimitsRefresh(false);
      setNow(Date.now());
    }
  }, [limitsReport]);

  useEffect(() => {
    const refresh = () =>
      actions.loadSpending(open ? { days, folder } : { days: 0, folder: false });
    refresh();
    const timer = running ? setInterval(refresh, 15000) : setInterval(refresh, 60000);
    return () => clearInterval(timer);
  }, [actions, open, days, folder, running]);

  useEffect(() => {
    if (!open) return;
    actions.loadLimits(false);
    if (!isLimits) return;
    setNow(Date.now());
    const clock = setInterval(() => setNow(Date.now()), 30000);
    const poll = setInterval(() => actions.loadLimits(false), 60000);
    return () => {
      clearInterval(clock);
      clearInterval(poll);
    };
  }, [actions, open, isLimits]);

  useEffect(() => {
    const el = dialog.current;
    if (!open || !el) return;
    el.showModal();
    el.focus({ preventScroll: true });
    return () => {
      setSelectedModelKey(null);
      el.close();
      document.querySelector<HTMLTextAreaElement>(".composer textarea")?.focus();
    };
  }, [open]);

  const activeReport =
    report && report.days === days && report.folder === folder ? report : keptReport;
  const showingKept =
    activeReport !== null && (activeReport.days !== days || activeReport.folder !== folder);
  const isRefreshing = isLimits
    ? manualLimitsRefresh || Boolean(limitsReport?.refreshing)
    : manualRefresh || Boolean(activeReport?.refreshing);

  const menuProviders = useMemo<readonly LimitProvider[]>(() => {
    if (!isLimits) return PROVIDERS;
    const reported = limitsReport?.providers.map((p) => p.provider) ?? [];
    return reported.length > 0 ? reported : LIMIT_PROVIDERS;
  }, [isLimits, limitsReport]);

  const selectedModel = useMemo<ModelSummary | null>(() => {
    if (!selectedModelKey || !activeReport) return null;
    const total = totals();
    let targetProvider: Provider | null = null;
    let targetModel = "";
    const targetValues = totals();
    for (const bucket of activeReport.buckets) {
      for (const row of bucket.rows) {
        if (hiddenSpendingSet.has(row.provider)) continue;
        add(total, row.values);
        if (`${row.provider}:${row.model}` === selectedModelKey) {
          targetProvider = row.provider;
          targetModel = row.model;
          add(targetValues, row.values);
        }
      }
    }
    if (!targetProvider) return null;
    return {
      key: selectedModelKey,
      provider: targetProvider,
      model: targetModel,
      values: targetValues,
      costShare: total.cost > 0 ? targetValues.cost / total.cost : 0,
      tokenShare: total.tokens > 0 ? targetValues.tokens / total.tokens : 0,
    };
  }, [selectedModelKey, activeReport, hiddenSpendingSet]);

  const dateRangeLabel = useMemo(() => {
    if (!activeReport) return "";
    if (activeReport.days === 1 && activeReport.sinceTime && activeReport.untilTime) {
      return `${formatHourFull(activeReport.sinceTime)} to ${formatHourFull(activeReport.untilTime)}`;
    }
    return `${formatDayLabel(activeReport.sinceDay)} to ${formatDayLabel(activeReport.untilDay)}`;
  }, [activeReport]);

  const todayTotal = sumRows(today?.buckets[0]?.rows ?? []);
  const todayIncomplete = today?.partial || todayTotal.unpriced > 0;
  const todayBadge =
    todayTotal.unpriced > 0 && todayTotal.unpriced === todayTotal.tokens && todayTotal.cost === 0
      ? "—"
      : formatBadgeUsd(todayTotal.cost);
  const hint =
    "Today's estimated API cost across local sessions" +
    (todayIncomplete ? " (partial)" : "") +
    " · Usage (/usage)";

  return (
    <>
      <button
        type="button"
        className="status-button spend-button"
        title={hint}
        aria-label={hint}
        onClick={() => actions.setUsageOpen(true)}
      >
        <ChartNoAxesColumn size={15} />
        {today ? todayBadge : "…"}
        {todayIncomplete ? "*" : ""}
      </button>
      {open &&
        createPortal(
          <dialog
            ref={dialog}
            tabIndex={-1}
            aria-label="Usage"
            className="spending"
            onKeyDown={(e) => {
              e.stopPropagation();
              if (e.key === "Escape") {
                e.preventDefault();
                if (selectedModelKey) setSelectedModelKey(null);
                else actions.setUsageOpen(false);
              }
            }}
            onCancel={(e) => {
              e.preventDefault();
              if (selectedModelKey) setSelectedModelKey(null);
              else actions.setUsageOpen(false);
            }}
          >
            <div
              className="usage-shell"
              onWheel={(event) => {
                if (event.target === event.currentTarget && scroll.current)
                  scroll.current.scrollTop += event.deltaY;
              }}
            >
              <header className="usage-header" data-limits={isLimits ? "true" : undefined}>
                <div className="usage-header-inner">
                  <nav aria-label="Usage breadcrumb" className="usage-breadcrumb">
                    <h1>Usage</h1>
                    {!isLimits && (
                      <>
                        <span className="usage-sep" aria-hidden="true">
                          /
                        </span>
                        <ScopeMenu
                          folder={folder}
                          partial={Boolean(activeReport?.partial)}
                          onChange={(next) => updatePrefs({ folder: next })}
                        />
                      </>
                    )}
                    <span className="usage-sep" aria-hidden="true">
                      /
                    </span>
                    <ProviderMenu
                      providers={menuProviders}
                      hidden={hiddenLimitSet}
                      onChange={(next) => updatePrefs({ hiddenProviders: next })}
                    />
                  </nav>
                  {!isLimits && dateRangeLabel && (
                    <span className="usage-range">{dateRangeLabel}</span>
                  )}
                  <div className="usage-controls">
                    <div className="usage-controls-wide">
                      {!isLimits && (
                        <fieldset className="usage-segmented" aria-label="Usage period">
                          {PERIOD_OPTIONS.map((opt) => (
                            <button
                              key={opt.days}
                              type="button"
                              aria-pressed={days === opt.days}
                              onClick={() => updatePrefs({ days: opt.days })}
                            >
                              {opt.label}
                            </button>
                          ))}
                        </fieldset>
                      )}
                      <fieldset className="usage-segmented" aria-label="Usage metric">
                        {METRIC_OPTIONS.map((opt) => (
                          <button
                            key={opt.value}
                            type="button"
                            aria-pressed={metric === opt.value}
                            onClick={() => {
                              if (opt.value === "limits") setNow(Date.now());
                              updatePrefs({ metric: opt.value });
                            }}
                          >
                            {opt.label}
                          </button>
                        ))}
                      </fieldset>
                    </div>
                    <div className="usage-controls-compact">
                      {!isLimits && (
                        <CompactSelectMenu
                          ariaLabel="Usage period"
                          value={prefs.days}
                          options={PERIOD_OPTIONS.map((o) => ({ value: o.days, label: o.label }))}
                          onChange={(next) => updatePrefs({ days: next })}
                        />
                      )}
                      <CompactSelectMenu
                        ariaLabel="Usage metric"
                        value={metric}
                        options={METRIC_OPTIONS}
                        onChange={(next) => {
                          if (next === "limits") setNow(Date.now());
                          updatePrefs({ metric: next });
                        }}
                      />
                    </div>
                    <button
                      type="button"
                      className="usage-icon-btn"
                      aria-label={isLimits ? "Refresh limits" : "Refresh usage"}
                      aria-busy={isRefreshing}
                      title={isLimits ? "Refresh limits" : "Refresh usage"}
                      onClick={() => {
                        if (isLimits) {
                          setManualLimitsRefresh(true);
                          actions.loadLimits(true);
                        } else {
                          setManualRefresh(true);
                          actions.loadSpending({ days, folder, force: true });
                        }
                      }}
                    >
                      <RefreshCw size={14} />
                    </button>
                    <button
                      type="button"
                      className="usage-icon-btn"
                      aria-label="Close usage"
                      title="Close (Esc)"
                      onClick={() => actions.setUsageOpen(false)}
                    >
                      <X size={15} />
                    </button>
                  </div>
                </div>
              </header>
              <div className="usage-scroll" ref={scroll}>
                <div className="usage-container">
                  {isLimits ? (
                    limitsReport ? (
                      <UsageLimitsView
                        report={limitsReport}
                        hiddenProviders={hiddenLimitSet}
                        showUsed={prefs.showUsed}
                        dimming={isRefreshing}
                        now={now}
                        onToggleShowUsed={() => updatePrefs({ showUsed: !prefs.showUsed })}
                      />
                    ) : (
                      <UsageLimitsSkeleton />
                    )
                  ) : activeReport ? (
                    <UsageBody
                      report={activeReport}
                      metric={metric}
                      hiddenProviders={hiddenSpendingSet}
                      dimming={showingKept || isRefreshing}
                      onSelectModel={setSelectedModelKey}
                    />
                  ) : (
                    <UsageSkeleton />
                  )}
                </div>
              </div>
              {!isLimits && selectedModel && activeReport && (
                <ModelDetailModal
                  model={selectedModel}
                  report={activeReport}
                  metric={metric}
                  onClose={() => setSelectedModelKey(null)}
                />
              )}
            </div>
          </dialog>,
          document.body,
        )}
    </>
  );
}
