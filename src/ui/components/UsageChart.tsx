import { type CSSProperties, useCallback, useLayoutEffect, useMemo, useRef, useState } from "react";
import { LIMIT_PROVIDER_META, type LimitProvider } from "../../shared/limits";
import { PROVIDER_META, type Provider, type Totals } from "../../shared/spending";

const CHART_WIDTH = 960;
const CHART_HEIGHT = 260;
const TOP_PAD = 8;
const PLOT_HEIGHT = CHART_HEIGHT - TOP_PAD;
const Y_STEPS = 4;

const LOGO_URLS = new Map(
  Object.entries(
    import.meta.glob<string>("../agents/*.svg", { eager: true, import: "default" }),
  ).map(([path, url]) => [path.slice(path.lastIndexOf("/") + 1, -4), url]),
);

const MASK_LOGOS = new Set(["codex", "grok", "cursor"]);

type LogoStyle = CSSProperties & Record<"--logo", string>;

export function ProviderLogo({ provider, size = 16 }: { provider: LimitProvider; size?: number }) {
  const meta = LIMIT_PROVIDER_META[provider];
  const url = LOGO_URLS.get(meta.logo);
  if (!url) return null;
  const style: LogoStyle = {
    "--logo": `url("${url}")`,
    width: `${size}px`,
    height: `${size}px`,
  };
  return (
    <span
      className="agent-logo usage-provider-logo"
      data-mask={MASK_LOGOS.has(meta.logo) ? "" : undefined}
      style={style}
      aria-hidden="true"
    />
  );
}

const USD_FMT = new Intl.NumberFormat("en-US", {
  style: "currency",
  currency: "USD",
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
});
const INT_FMT = new Intl.NumberFormat("en-US");
const PCT_FMT = new Intl.NumberFormat("en-US", {
  style: "percent",
  minimumFractionDigits: 1,
  maximumFractionDigits: 1,
});
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const SUFFIXES = ["K", "M", "B", "T"];

export function formatUsd(n: number): string {
  return USD_FMT.format(n);
}

export function formatBadgeUsd(n: number): string {
  return n > 0 && n < 0.005 ? "<$0.01" : USD_FMT.format(n);
}

export function formatCount(n: number): string {
  return INT_FMT.format(Math.round(n));
}

function formatSignificant(n: number): string {
  const abs = Math.abs(n);
  const digits = abs >= 100 ? 0 : abs >= 10 ? 1 : 2;
  return n.toFixed(digits).replace(/\.0+$/, "");
}

export function formatCompactTokens(n: number): string {
  if (Math.abs(Math.round(n)) < 1000) return INT_FMT.format(Math.round(n));
  let val = n / 1000;
  let idx = 0;
  while (Math.abs(Number(formatSignificant(val))) >= 1000 && idx < SUFFIXES.length - 1) {
    val /= 1000;
    idx += 1;
  }
  return `${formatSignificant(val)}${SUFFIXES[idx] ?? "T"}`;
}

export function formatPercent(share: number): string {
  const pct = share * 100;
  if (pct > 0 && pct < 0.1) return "<0.1%";
  if (pct < 100 && pct > 99.9) return ">99.9%";
  return PCT_FMT.format(Number(pct.toFixed(1)) / 100);
}

export function formatDayLabel(isoDay: string): string {
  const parts = isoDay.split("-");
  const month = Number(parts[1]);
  const day = Number(parts[2]);
  if (!Number.isFinite(month) || !Number.isFinite(day)) return isoDay;
  return `${MONTHS[month - 1] ?? ""} ${day}`;
}

export function formatHourShort(isoHour: string): string {
  const d = new Date(isoHour);
  if (Number.isNaN(d.getTime())) return isoHour;
  return d.toLocaleTimeString("en-US", { hour: "numeric", hour12: true });
}

export function formatHourFull(isoHour: string): string {
  const d = new Date(isoHour);
  if (Number.isNaN(d.getTime())) return isoHour;
  return d.toLocaleString("en-US", {
    month: "short",
    day: "numeric",
    hour: "numeric",
    hour12: true,
  });
}

export function formatHourTooltip(isoHour: string, referenceIso?: string): string {
  const d = new Date(isoHour);
  const ref = referenceIso ? new Date(referenceIso) : new Date();
  if (Number.isNaN(d.getTime()) || Number.isNaN(ref.getTime())) return formatHourFull(isoHour);
  const dayMs = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const diffDays = Math.round((dayMs(ref) - dayMs(d)) / 86400000);
  const hourStr = formatHourShort(isoHour);
  if (diffDays === 0) return `${hourStr} today`;
  if (diffDays === 1) return `${hourStr} yesterday`;
  return formatHourFull(isoHour);
}

type Point = { x: number; y: number };
type CubicSegment = { from: Point; c1: Point; c2: Point; to: Point };

function monotoneSlopes(points: Point[]): number[] {
  const n = points.length;
  if (n < 2) return [0];
  const secants: number[] = [];
  for (let i = 0; i < n - 1; i++) {
    const a = points[i];
    const b = points[i + 1];
    const dx = (b?.x ?? 0) - (a?.x ?? 0);
    const dy = (b?.y ?? 0) - (a?.y ?? 0);
    secants.push(dx === 0 ? 0 : dy / dx);
  }
  const tangents = Array.from({ length: n }, () => 0);
  tangents[0] = secants[0] ?? 0;
  tangents[n - 1] = secants[n - 2] ?? 0;
  for (let i = 1; i < n - 1; i++) {
    const prev = secants[i - 1] ?? 0;
    const next = secants[i] ?? 0;
    tangents[i] = prev * next <= 0 ? 0 : (prev + next) / 2;
  }
  for (let i = 0; i < n - 1; i++) {
    const d = secants[i] ?? 0;
    if (d === 0) {
      tangents[i] = 0;
      tangents[i + 1] = 0;
      continue;
    }
    const alpha = (tangents[i] ?? 0) / d;
    const beta = (tangents[i + 1] ?? 0) / d;
    const sq = alpha * alpha + beta * beta;
    if (sq > 9) {
      const tau = 3 / Math.sqrt(sq);
      tangents[i] = tau * alpha * d;
      tangents[i + 1] = tau * beta * d;
    }
  }
  return tangents;
}

function buildSpline(points: Point[]): CubicSegment[] {
  if (points.length < 2) return [];
  const tangents = monotoneSlopes(points);
  const segs: CubicSegment[] = [];
  for (let i = 0; i < points.length - 1; i++) {
    const p0 = points[i];
    const p1 = points[i + 1];
    if (!p0 || !p1) continue;
    const dx = p1.x - p0.x;
    segs.push({
      from: p0,
      c1: { x: p0.x + dx / 3, y: p0.y + ((tangents[i] ?? 0) * dx) / 3 },
      c2: { x: p1.x - dx / 3, y: p1.y - ((tangents[i + 1] ?? 0) * dx) / 3 },
      to: p1,
    });
  }
  return segs;
}

function splineLinePath(segs: CubicSegment[]): string {
  const first = segs[0];
  if (!first) return "";
  let d = `M${first.from.x.toFixed(2)},${first.from.y.toFixed(2)}`;
  for (const s of segs) {
    d += ` C${s.c1.x.toFixed(2)},${s.c1.y.toFixed(2)} ${s.c2.x.toFixed(2)},${s.c2.y.toFixed(2)} ${s.to.x.toFixed(2)},${s.to.y.toFixed(2)}`;
  }
  return d;
}

function splineAreaPath(line: string): string {
  return line === "" ? "" : `${line} L${CHART_WIDTH},${CHART_HEIGHT} L0,${CHART_HEIGHT} Z`;
}

function niceScale(maxVal: number, minStep: number) {
  if (maxVal <= 0) return { max: 0, ticks: [0] };
  const raw = maxVal / Y_STEPS;
  const pow = 10 ** Math.floor(Math.log10(raw));
  const norm = raw / pow;
  const step = Math.max((norm > 5 ? 10 : norm > 2 ? 5 : norm > 1 ? 2 : 1) * pow, minStep);
  const max = Math.ceil(maxVal / step) * step;
  const ticks: number[] = [];
  for (let v = 0; v <= max + step * 1e-6; v += step) ticks.push(v);
  return { max, ticks };
}

function yPos(value: number, max: number): number {
  return max === 0 ? CHART_HEIGHT : CHART_HEIGHT - (value / max) * PLOT_HEIGHT;
}

export type ChartBucket = {
  key: string;
  axisLabel: string;
  tooltipLabel: string;
  byProvider: Map<Provider, Totals>;
};

export function UsageAreaChart({
  buckets,
  providers,
  metric,
  loading,
}: {
  buckets: ChartBucket[];
  providers: Provider[];
  metric: "cost" | "tokens";
  loading?: boolean;
}) {
  const [bucketIndex, setBucketIndex] = useState<number | null>(null);
  const plotRef = useRef<HTMLDivElement>(null);
  const tipRef = useRef<HTMLDivElement>(null);
  const cursorRef = useRef<{ x: number; y: number } | null>(null);

  const hoverIdx =
    bucketIndex === null || buckets.length === 0 ? null : Math.min(buckets.length - 1, bucketIndex);

  const positionTooltip = useCallback(() => {
    const plot = plotRef.current;
    const tip = tipRef.current;
    const cur = cursorRef.current;
    if (!plot || !tip || !cur) return;
    const tw = tip.offsetWidth;
    const th = tip.offsetHeight;
    const pw = plot.clientWidth;
    const ph = plot.clientHeight;
    const x = cur.x + 12 + tw <= pw ? cur.x + 12 : cur.x - 12 - tw;
    const y = cur.y + 12 + th <= ph ? cur.y + 12 : cur.y - 12 - th;
    const clampedX = Math.min(Math.max(0, x), Math.max(0, pw - tw));
    const clampedY = Math.min(Math.max(0, y), Math.max(0, ph - th));
    tip.style.setProperty("--usage-tip-left", `${clampedX}px`);
    tip.style.setProperty("--usage-tip-top", `${clampedY}px`);
  }, []);

  useLayoutEffect(() => {
    if (hoverIdx !== null) positionTooltip();
  });

  const { scale, stepX, series, valOf, formatVal } = useMemo(() => {
    const valOf = (b: ChartBucket, p: Provider) => {
      const v = b.byProvider.get(p);
      if (!v) return 0;
      return metric === "tokens" ? v.tokens : v.cost;
    };

    let peak = 0;
    for (const b of buckets) {
      for (const p of providers) {
        const val = valOf(b, p);
        if (val > peak) peak = val;
      }
    }
    const scale = niceScale(peak, metric === "tokens" ? 1 : 0.01);
    const stepX = buckets.length < 2 ? 0 : CHART_WIDTH / (buckets.length - 1);
    const formatVal = (v: number) => (metric === "tokens" ? formatCompactTokens(v) : formatUsd(v));

    const series = providers
      .map((p) => {
        const pts: Point[] = buckets.map((b, i) => ({
          x: i * stepX,
          y: yPos(valOf(b, p), scale.max),
        }));
        const line = splineLinePath(buildSpline(pts));
        let sum = 0;
        for (const b of buckets) sum += valOf(b, p);
        return { provider: p, total: sum, line, area: splineAreaPath(line) };
      })
      .sort((a, b) => b.total - a.total);

    return { scale, stepX, series, valOf, formatVal };
  }, [buckets, providers, metric]);

  const firstLabel = buckets[0]?.axisLabel ?? "";
  const midLabel = buckets[Math.floor(buckets.length / 2)]?.axisLabel ?? "";
  const lastLabel = buckets.at(-1)?.axisLabel ?? "";
  const hoveredBucket = hoverIdx === null ? undefined : buckets[hoverIdx];
  const hoveredTotal = hoveredBucket
    ? providers.reduce((sum, p) => sum + valOf(hoveredBucket, p), 0)
    : 0;

  return (
    <div className={`usage-chart${loading ? " usage-dimming" : ""}`}>
      <div className="usage-chart-main">
        <div className="usage-y-axis" aria-hidden="true">
          {scale.ticks.map((tick) => (
            <span
              key={tick}
              className="usage-y-tick"
              style={{ top: `${(yPos(tick, scale.max) / CHART_HEIGHT) * 100}%` }}
            >
              {tick === 0 ? "0" : formatVal(tick)}
            </span>
          ))}
        </div>
        <div
          ref={plotRef}
          className="usage-plot"
          role="img"
          aria-label="Usage trend chart"
          onMouseMove={(e) => {
            const el = plotRef.current;
            if (!el || buckets.length === 0) return;
            const rect = el.getBoundingClientRect();
            if (rect.width === 0) return;
            const x = Math.min(rect.width, Math.max(0, e.clientX - rect.left));
            const y = Math.min(rect.height, Math.max(0, e.clientY - rect.top));
            cursorRef.current = { x, y };
            positionTooltip();
            setBucketIndex(Math.round((x / rect.width) * (buckets.length - 1)));
          }}
          onMouseLeave={() => {
            cursorRef.current = null;
            setBucketIndex(null);
          }}
        >
          <svg
            className="usage-svg"
            viewBox={`0 0 ${CHART_WIDTH} ${CHART_HEIGHT}`}
            preserveAspectRatio="none"
            aria-hidden="true"
          >
            {scale.ticks.map((tick) => {
              const y = yPos(tick, scale.max);
              return (
                <line
                  key={tick}
                  x1={0}
                  x2={CHART_WIDTH}
                  y1={y}
                  y2={y}
                  className="usage-grid-line"
                  vectorEffect="non-scaling-stroke"
                />
              );
            })}
            {series.map((s) => (
              <path
                key={`area-${s.provider}`}
                d={s.area}
                fill={PROVIDER_META[s.provider].color}
                fillOpacity={0.12}
              />
            ))}
            {series.map((s) => (
              <path
                key={`line-${s.provider}`}
                d={s.line}
                fill="none"
                stroke={PROVIDER_META[s.provider].color}
                strokeWidth={2}
                vectorEffect="non-scaling-stroke"
              />
            ))}
            {hoverIdx !== null && (
              <line
                x1={hoverIdx * stepX}
                x2={hoverIdx * stepX}
                y1={TOP_PAD}
                y2={CHART_HEIGHT}
                className="usage-crosshair"
                vectorEffect="non-scaling-stroke"
              />
            )}
          </svg>
          {hoveredBucket && (
            <div ref={tipRef} className="usage-tooltip">
              <div className="usage-tooltip-head">{hoveredBucket.tooltipLabel}</div>
              {providers.map((p) => (
                <div key={p} className="usage-tooltip-row">
                  <span className="usage-tooltip-label">
                    <ProviderLogo provider={p} size={12} />
                    {PROVIDER_META[p].label}
                  </span>
                  <span className="usage-tooltip-val">{formatVal(valOf(hoveredBucket, p))}</span>
                </div>
              ))}
              {providers.length > 1 && (
                <div className="usage-tooltip-row usage-tooltip-total">
                  <span className="usage-tooltip-label">Total</span>
                  <span className="usage-tooltip-val">{formatVal(hoveredTotal)}</span>
                </div>
              )}
            </div>
          )}
        </div>
      </div>
      <div className="usage-x-axis" aria-hidden="true">
        <span>{firstLabel}</span>
        <span>{midLabel}</span>
        <span>{lastLabel}</span>
      </div>
    </div>
  );
}

export type BarSegment = {
  label: string;
  value: number;
  color: string;
};

export function SegmentedBar({
  label,
  segments,
  format,
  aside,
}: {
  label: string;
  segments: BarSegment[];
  format: (value: number) => string;
  aside?: React.ReactNode;
}) {
  const active = segments.filter((s) => s.value > 0);
  const sum = active.reduce((acc, s) => acc + s.value, 0);
  if (sum <= 0) return null;
  return (
    <div className="usage-bar-block">
      <div className="usage-bar-head">
        <h3>{label}</h3>
        {aside}
      </div>
      <div className="usage-bar-track" aria-hidden="true">
        {active.map((seg) => (
          <div
            key={seg.label}
            className="usage-bar-seg"
            style={{
              flex: `${(seg.value / sum) * 100} 1 0`,
              backgroundColor: seg.color,
            }}
            title={`${seg.label} · ${format(seg.value)} · ${formatPercent(seg.value / sum)}`}
          />
        ))}
      </div>
      <ul className="usage-bar-legend" aria-label={label}>
        {active.map((seg) => (
          <li key={seg.label} className="usage-bar-item">
            <span
              className="usage-bar-swatch"
              style={{ backgroundColor: seg.color }}
              aria-hidden="true"
            />
            <span className="usage-bar-name">{seg.label}</span>
            <span className="usage-bar-val">{format(seg.value)}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}
