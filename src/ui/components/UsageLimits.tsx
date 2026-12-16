import { AlertTriangle, Minus, RotateCcw, TrendingDown, TrendingUp } from "lucide-react";
import { type CSSProperties, useEffect, useRef, useState } from "react";
import {
  LIMIT_PROVIDER_META,
  type LimitProvider,
  type LimitWindow,
  type ProviderLimits,
  type ResetCredits,
  type UsageLimitsReport,
} from "../../shared/limits";
import { ProviderLogo } from "./UsageChart";

const MINUTE_MS = 60_000;
const HOUR_MS = 60 * MINUTE_MS;
const DAY_MS = 24 * HOUR_MS;

type PaceKind = "ahead" | "on" | "under";

function remainingPercentOf(win: LimitWindow): number {
  return Math.max(0, Math.min(100, Math.round(100 - win.usedPercent)));
}

function displayPercentOf(remaining: number, showUsed: boolean): number {
  return showUsed ? 100 - remaining : remaining;
}

function timeLeftPercentOf(win: LimitWindow, now: number): number | null {
  if (!win.resetsAt || !win.windowDurationMins || win.windowDurationMins <= 0) return null;
  const resetMs = Date.parse(win.resetsAt);
  if (!Number.isFinite(resetMs)) return null;
  const durationMs = win.windowDurationMins * MINUTE_MS;
  const msLeft = resetMs - now;
  if (msLeft <= 0 || msLeft >= durationMs) return null;
  return Math.max(0, Math.min(100, Math.round((msLeft / durationMs) * 100)));
}

function paceOf(win: LimitWindow, now: number): PaceKind | null {
  const timeLeft = timeLeftPercentOf(win, now);
  if (timeLeft === null) return null;
  const remaining = remainingPercentOf(win);
  const diff = timeLeft - remaining;
  if (diff > 5) return "ahead";
  if (diff < -5) return "under";
  return "on";
}

function formatDuration(ms: number): string {
  const clamped = Math.max(0, ms);
  const days = Math.floor(clamped / DAY_MS);
  const hours = Math.floor((clamped % DAY_MS) / HOUR_MS);
  const minutes = Math.floor((clamped % HOUR_MS) / MINUTE_MS);
  if (days > 0) return `${days}d ${hours}h`;
  if (hours > 0) return `${hours}h ${minutes}m`;
  return `${clamped > 0 ? Math.max(1, minutes) : 0}m`;
}

function formatResetCountdown(
  win: LimitWindow,
  now: number,
  style: "full" | "in" | "refill",
): string | null {
  if (!win.resetsAt) return null;
  const resetMs = Date.parse(win.resetsAt);
  if (!Number.isFinite(resetMs)) return null;
  const msLeft = resetMs - now;
  if (msLeft <= -MINUTE_MS) return "Resets momentarily";
  if (msLeft <= 0) return "resets now";
  const dur = formatDuration(msLeft);
  if (style === "refill") return `↻ ${dur}`;
  if (style === "in") return `in ${dur}`;
  return `resets in ${dur}`;
}

function formatResetTimestamp(iso: string, now: number): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  const nowDate = new Date(now);
  const sameDay =
    date.getFullYear() === nowDate.getFullYear() &&
    date.getMonth() === nowDate.getMonth() &&
    date.getDate() === nowDate.getDate();
  if (sameDay) {
    return date.toLocaleTimeString("en-US", { hour: "numeric", minute: "2-digit" });
  }
  return date.toLocaleString("en-US", {
    weekday: "short",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  });
}

function paceTickStyles(percent: number | null): {
  tick: CSSProperties;
  gap: CSSProperties;
  gappedTrack: CSSProperties;
} | null {
  if (percent === null) return null;
  const center = `clamp(3px, ${percent}%, calc(100% - 3px))`;
  const left = `calc(${center} - 3px)`;
  const right = `calc(${center} + 3px)`;
  const top = "-1px";
  const bottom = "calc(100% + 1px)";
  return {
    tick: { left: center },
    gap: {
      clipPath: `polygon(${top} ${top}, ${left} ${top}, ${left} ${bottom}, ${right} ${bottom}, ${right} ${top}, ${bottom} ${top}, ${bottom} ${bottom}, ${top} ${bottom})`,
    },
    gappedTrack: {
      backgroundColor: "transparent",
      backgroundImage: `linear-gradient(to right, var(--well) ${left}, transparent ${left}, transparent ${right}, var(--well) ${right})`,
    },
  };
}

function creditSummary(credits: ResetCredits, now: number): string {
  const count = credits.availableCount;
  if (count <= 0) return "No reset credits banked";
  const base = `${count} ${count === 1 ? "reset credit" : "reset credits"} banked`;
  if (!credits.nextExpiresAt) return base;
  const ms = Date.parse(credits.nextExpiresAt) - now;
  if (!Number.isFinite(ms) || ms <= 0) return base;
  return `${base} · expires in ${formatDuration(ms)}`;
}

const PACE_LABELS = {
  ahead: "Ahead of pace: spending faster than the window elapses",
  on: "On pace with the window",
  under: "Under pace: headroom left for the rest of the window",
} satisfies Record<PaceKind, string>;

function PaceBadge({ pace }: { pace: PaceKind }) {
  const label = PACE_LABELS[pace];
  return (
    <span className="usage-pace-wrap" title={label} role="img" aria-label={label}>
      {pace === "ahead" ? (
        <TrendingUp size={14} aria-hidden="true" />
      ) : pace === "under" ? (
        <TrendingDown size={14} aria-hidden="true" />
      ) : (
        <Minus size={14} aria-hidden="true" />
      )}
    </span>
  );
}

function LimitBar({
  provider,
  window: win,
  color,
  now,
  showUsed,
}: {
  provider: ProviderLimits;
  window: LimitWindow;
  color: string;
  now: number;
  showUsed: boolean;
}) {
  const [barHovered, setBarHovered] = useState(false);
  const [popHovered, setPopHovered] = useState(false);
  const [pinned, setPinned] = useState(false);
  const [below, setBelow] = useState(false);
  const [showEmail, setShowEmail] = useState(false);
  const wrapRef = useRef<HTMLDivElement>(null);

  const hoverTimer = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(hoverTimer.current), []);

  const open = barHovered || popHovered || pinned;

  useEffect(() => {
    if (!pinned) return;
    const onPointerDown = (e: PointerEvent) => {
      const target = e.target;
      if (wrapRef.current && target instanceof Node && !wrapRef.current.contains(target)) {
        setPinned(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") setPinned(false);
    };
    window.addEventListener("pointerdown", onPointerDown);
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("pointerdown", onPointerDown);
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [pinned]);

  const remaining = remainingPercentOf(win);
  const displayPct = displayPercentOf(remaining, showUsed);
  const timeLeft = timeLeftPercentOf(win, now);
  const pacePct = timeLeft === null ? null : displayPercentOf(timeLeft, showUsed);
  const tick = paceTickStyles(pacePct);
  const refillLabel = formatResetCountdown(win, now, "refill");
  const fullLabel = formatResetCountdown(win, now, "full");
  const inLabel = formatResetCountdown(win, now, "in");
  const creditCount = provider.resetCredits?.availableCount ?? 0;

  const ariaParts = [
    `${provider.label} ${win.label}: ${displayPct}% ${showUsed ? "used" : "left"}`,
    fullLabel,
    timeLeft !== null ? `${timeLeft}% of the window left` : null,
  ].filter(Boolean);

  const updatePlacement = () => {
    const rect = wrapRef.current?.getBoundingClientRect();
    if (!rect) return;
    setBelow(rect.top < 250);
  };

  return (
    <div ref={wrapRef} className="usage-limit-bar-wrap">
      <button
        type="button"
        className="usage-limit-bar"
        aria-label={ariaParts.join(", ")}
        aria-expanded={open}
        style={tick?.gappedTrack}
        onMouseEnter={() => {
          hoverTimer.current = window.setTimeout(() => {
            updatePlacement();
            setBarHovered(true);
          }, 150);
        }}
        onMouseLeave={() => {
          window.clearTimeout(hoverTimer.current);
          setBarHovered(false);
        }}
        onFocus={() => {
          updatePlacement();
          setBarHovered(true);
        }}
        onBlur={(e) => {
          const next = e.relatedTarget;
          if (!(next instanceof Node && wrapRef.current?.contains(next))) {
            setBarHovered(false);
          }
        }}
        onClick={() => {
          updatePlacement();
          setPinned((v) => !v);
        }}
      >
        <div className="usage-limit-bar-clip" aria-hidden="true">
          <div className="usage-limit-bar-layer" style={tick?.gap}>
            <div className="usage-limit-bar-fill-wrap" style={{ width: `${displayPct}%` }}>
              <div className="usage-limit-bar-fill" style={{ backgroundColor: color }} />
            </div>
          </div>
        </div>
        {tick && <span className="usage-limit-tick" style={tick.tick} aria-hidden="true" />}
        {(refillLabel || creditCount > 0) && (
          <div className="usage-limit-bar-content">
            <span className="usage-limit-pill">
              {refillLabel ?? ""}
              {creditCount > 0 && (
                <>
                  {refillLabel && (
                    <span className="usage-limit-pill-sep" aria-hidden="true">
                      ·
                    </span>
                  )}
                  <span className="usage-limit-credit-badge" aria-hidden="true">
                    <RotateCcw size={11} />
                    {creditCount}
                  </span>
                </>
              )}
            </span>
          </div>
        )}
      </button>

      {open && (
        <div
          role="dialog"
          aria-label={`${provider.label} ${win.label} details`}
          className={`usage-limit-popover-pos${below ? " usage-limit-popover-below" : ""}`}
          onMouseEnter={() => setPopHovered(true)}
          onMouseLeave={() => setPopHovered(false)}
        >
          <div className="usage-limit-popover">
            <div className="usage-limit-pop-head">
              <span className="usage-limit-pop-title">
                <ProviderLogo provider={provider.provider} size={16} />
                <span>{provider.label}</span>
              </span>
              {provider.email && (
                <button
                  type="button"
                  className="usage-limit-email-btn"
                  title={showEmail ? "Click to hide email" : "Click to reveal email"}
                  onClick={() => setShowEmail((v) => !v)}
                >
                  {showEmail ? provider.email : redactEmail(provider.email)}
                </button>
              )}
            </div>
            {provider.plan && (
              <div className="usage-limit-pop-group">
                <div className="usage-limit-pop-row">
                  <span className="usage-limit-pop-k">Plan</span>
                  <span className="usage-limit-pop-v">{provider.plan}</span>
                </div>
              </div>
            )}
            <div className="usage-limit-pop-group">
              <div className="usage-limit-pop-row">
                <span className="usage-limit-pop-k">{showUsed ? "Used" : "Left"}</span>
                <span className="usage-limit-pop-v">{displayPct}%</span>
              </div>
              {win.resetsAt && (
                <div className="usage-limit-pop-row">
                  <span className="usage-limit-pop-k">Resets</span>
                  <span className="usage-limit-pop-v">
                    {formatResetTimestamp(win.resetsAt, now)}
                    {inLabel ? ` · ${inLabel}` : ""}
                  </span>
                </div>
              )}
              {timeLeft !== null && (
                <div className="usage-limit-pop-row">
                  <span className="usage-limit-pop-k">Even pace</span>
                  <span className="usage-limit-pop-v">
                    {showUsed ? `${100 - timeLeft}% used by now` : `${timeLeft}% left by now`}
                  </span>
                </div>
              )}
            </div>
            {provider.resetCredits && provider.resetCredits.availableCount > 0 && (
              <div className="usage-limit-pop-group usage-limit-pop-credits">
                {provider.resetCredits.options && provider.resetCredits.options.length > 0 ? (
                  provider.resetCredits.options.map((opt) => (
                    <span key={opt.creditId}>
                      {opt.label} · {opt.availableCount} left
                    </span>
                  ))
                ) : (
                  <span>{creditSummary(provider.resetCredits, now)}</span>
                )}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

function redactEmail(email: string): string {
  const at = email.indexOf("@");
  if (at <= 0) return "••••";
  const local = email.slice(0, at);
  const domain = email.slice(at + 1);
  return `${local[0] ?? "•"}•••@${domain}`;
}

function WindowCard({
  provider,
  window: win,
  color,
  now,
  showUsed,
  onToggleShowUsed,
}: {
  provider: ProviderLimits;
  window: LimitWindow;
  color: string;
  now: number;
  showUsed: boolean;
  onToggleShowUsed: () => void;
}) {
  const remaining = remainingPercentOf(win);
  const displayPct = displayPercentOf(remaining, showUsed);
  const pace = paceOf(win, now);

  return (
    <div className="usage-limit-card">
      <div className="usage-limit-meta">
        <span className="usage-limit-label">{win.label}</span>
        <span className="usage-limit-stat">
          <span className="usage-limit-pct">{displayPct}%</span>
          <span className="usage-limit-sub">
            <button
              type="button"
              className="usage-limit-unit-btn"
              title={showUsed ? "Switch to % left" : "Switch to % used"}
              onClick={onToggleShowUsed}
            >
              {showUsed ? "used" : "left"}
            </button>
            {pace && <PaceBadge pace={pace} />}
          </span>
        </span>
      </div>
      <LimitBar provider={provider} window={win} color={color} now={now} showUsed={showUsed} />
      {win.description && <p className="usage-limit-desc">{win.description}</p>}
    </div>
  );
}

function ProviderLimitsSection({
  provider,
  now,
  showUsed,
  dimming,
  onToggleShowUsed,
}: {
  provider: ProviderLimits;
  now: number;
  showUsed: boolean;
  dimming: boolean;
  onToggleShowUsed: () => void;
}) {
  const meta = LIMIT_PROVIDER_META[provider.provider];
  const hasMonthly = provider.windows.some((w) => w.kind === "monthly");
  const showZeroCap = provider.zeroSpendCap === true && !hasMonthly;

  return (
    <section className={`usage-limit-section${dimming ? " usage-dimming" : ""}`}>
      <div className="usage-limit-section-head">
        <h2>
          <ProviderLogo provider={provider.provider} size={18} />
          <span>{provider.label}</span>
        </h2>
      </div>
      <div className="usage-limit-cards">
        {provider.windows.map((win) => (
          <WindowCard
            key={win.id}
            provider={provider}
            window={win}
            color={meta.color}
            now={now}
            showUsed={showUsed}
            onToggleShowUsed={onToggleShowUsed}
          />
        ))}
        {showZeroCap && (
          <div className="usage-limit-card">
            <div className="usage-limit-meta">
              <span className="usage-limit-label">Monthly spend</span>
            </div>
            <div className="usage-limit-zero-cap">$0 cap</div>
          </div>
        )}
      </div>
    </section>
  );
}

export function UsageLimitsSkeleton() {
  return (
    <div className="usage-limits-stack" aria-busy="true">
      {[0, 1].map((idx) => (
        <div key={idx} className="usage-limit-section">
          <div className="usage-skel usage-skel-title" />
          <div className="usage-limit-cards">
            {[0, 1].map((row) => (
              <div key={row} className="usage-limit-card">
                <div className="usage-limit-meta">
                  <div className="usage-skel usage-skel-xs" />
                  <div className="usage-skel usage-skel-lg" />
                </div>
                <div className="usage-skel usage-limit-bar-skel" />
              </div>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}

export function UsageLimitsView({
  report,
  hiddenProviders,
  showUsed,
  dimming,
  now,
  onToggleShowUsed,
}: {
  report: UsageLimitsReport;
  hiddenProviders: Set<LimitProvider>;
  showUsed: boolean;
  dimming: boolean;
  now: number;
  onToggleShowUsed: () => void;
}) {
  const visible = report.providers.filter((p) => !hiddenProviders.has(p.provider));
  const withWindows = visible.filter((p) => p.windows.length > 0 || p.zeroSpendCap);
  const notices: string[] = [];
  for (const item of visible) {
    if (item.windows.length > 0 || item.zeroSpendCap) continue;
    if (item.unavailable?.reason === "unsupported" && !item.unavailable.message) continue;
    const msg =
      item.unavailable?.message ??
      (item.unavailable?.reason === "probeFailed"
        ? "Could not read limits."
        : "No limits reported.");
    notices.push(`${item.label}: ${msg}`);
  }

  if (withWindows.length === 0 && notices.length === 0) {
    return (
      <div className="usage-limits-stack">
        <p className="usage-limits-empty">
          No provider on this machine reports subscription limits.
        </p>
      </div>
    );
  }

  return (
    <div className="usage-limits-stack">
      {withWindows.map((provider) => (
        <ProviderLimitsSection
          key={provider.provider}
          provider={provider}
          now={now}
          showUsed={showUsed}
          dimming={dimming}
          onToggleShowUsed={onToggleShowUsed}
        />
      ))}
      {notices.length > 0 && (
        <div className="usage-limit-notices" role="status">
          <AlertTriangle size={15} className="usage-warn-icon" aria-hidden="true" />
          <div className="usage-limit-notices-list">
            {notices.map((line) => (
              <p key={line}>{line}</p>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
