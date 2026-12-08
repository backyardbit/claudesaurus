import {
  CircleCheckIcon,
  CircleDashedIcon,
  CircleDotIcon,
  CircleXIcon,
  GitPullRequestIcon,
  LoaderIcon,
  RefreshCwIcon,
} from "lucide-react";
import { Children, isValidElement, type ReactNode } from "react";
import type {
  PullRequestActor,
  PullRequestCheck,
  PullRequestCheckStatus,
  PullRequestChecksState,
  PullRequestState,
} from "~/contracts";
import { Button, cn, openLink, Popover, PopoverPopup, PopoverTrigger } from "../ui";

export function formatRelativeTimeLabel(isoDate: string) {
  const ms = Date.parse(isoDate);
  if (Number.isNaN(ms)) return "";
  const s = Math.floor((Date.now() - ms) / 1000);
  if (s < 60) return "just now";
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ago`;
  const h = Math.floor(m / 60);
  return h < 24 ? `${h}h ago` : `${Math.floor(h / 24)}d ago`;
}

export const pullRequestStateToneClass = (state: PullRequestState, isDraft: boolean) =>
  state === "merged"
    ? "text-violet-600 dark:text-violet-300/90"
    : state === "closed"
      ? "text-red-600 dark:text-red-300/90"
      : isDraft
        ? "text-zinc-500 dark:text-zinc-400/80"
        : "text-emerald-600 dark:text-emerald-300/90";

export const friendlyReviewState = (v: string) =>
  v
    .toLowerCase()
    .replaceAll("_", " ")
    .replaceAll("-", " ")
    .replace(/^\w/u, (l) => l.toUpperCase());

const CHECK_STATUS = {
  pending: { label: "Running", Icon: LoaderIcon, tone: "animate-spin text-amber-500" },
  success: {
    label: "Passed",
    Icon: CircleCheckIcon,
    tone: "text-emerald-600 dark:text-emerald-300/90",
  },
  failure: { label: "Failed", Icon: CircleXIcon, tone: "text-destructive" },
  cancelled: { label: "Cancelled", Icon: CircleXIcon, tone: "text-destructive" },
  skipped: { label: "Skipped", Icon: CircleDashedIcon, tone: "text-muted-foreground/70" },
  neutral: { label: "Neutral", Icon: CircleDashedIcon, tone: "text-muted-foreground/70" },
} as const satisfies Record<
  PullRequestCheckStatus,
  { label: string; Icon: typeof CircleCheckIcon; tone: string }
>;

export const pullRequestCheckStatusLabel = (s: PullRequestCheckStatus) => CHECK_STATUS[s].label;
export const PullRequestCheckStatusIcon = ({ status }: { status: PullRequestCheckStatus }) => {
  const { Icon, tone } = CHECK_STATUS[status];
  return <Icon aria-hidden className={cn("size-3.5 shrink-0", tone)} />;
};

const CHECKS_STATE = {
  passing: {
    label: "All checks have passed",
    Icon: CircleCheckIcon,
    tone: "text-emerald-600 dark:text-emerald-300/90",
  },
  failing: {
    label: "Some checks were not successful",
    Icon: CircleXIcon,
    tone: "text-destructive",
  },
  pending: {
    label: "Some checks haven't completed yet",
    Icon: CircleDotIcon,
    tone: "text-amber-600 dark:text-amber-400/90",
  },
} as const satisfies Record<
  PullRequestChecksState,
  { label: string; Icon: typeof CircleCheckIcon; tone: string }
>;

export function pullRequestChecksState(
  checks: ReadonlyArray<PullRequestCheck>,
): PullRequestChecksState | null {
  const statuses = checks.map((c) => c.status);
  if (statuses.includes("failure") || statuses.includes("cancelled")) return "failing";
  if (statuses.includes("pending")) return "pending";
  return statuses.includes("success") ? "passing" : null;
}

export function summarizePullRequestChecks(checks: ReadonlyArray<PullRequestCheck>): string {
  if (checks.length === 0) return "No checks reported";
  const failed = checks.filter((c) => c.status === "failure" || c.status === "cancelled").length;
  const pending = checks.filter((c) => c.status === "pending").length;
  const passed = checks.filter((c) => c.status === "success").length;
  if (failed > 0) return `${failed} of ${checks.length} failing`;
  if (pending > 0) return `${pending} of ${checks.length} running`;
  return passed === checks.length ? "All checks passed" : `${passed} of ${checks.length} passing`;
}

export function PullRequestChecksPopover({
  checksState,
  checks,
  className,
}: {
  checksState: PullRequestChecksState;
  checks: ReadonlyArray<PullRequestCheck>;
  className?: string;
}) {
  const { label, Icon, tone } = CHECKS_STATE[checksState];
  return (
    <Popover>
      <PopoverTrigger
        render={
          <span
            role="button"
            tabIndex={0}
            aria-label={`Checks: ${label}`}
            className={cn("inline-flex shrink-0 cursor-pointer items-center", className)}
          />
        }
        onClick={(e) => e.stopPropagation()}
      >
        <Icon aria-hidden className={cn("size-3.5", tone)} />
      </PopoverTrigger>
      <PopoverPopup align="start" className="w-80 max-w-full" side="bottom">
        <p className="mb-2 text-sm font-medium">{label}</p>
        <p className="mb-2 text-xs text-muted-foreground">{summarizePullRequestChecks(checks)}</p>
        {checks.length === 0 ? (
          <p className="text-xs text-muted-foreground">No checks reported</p>
        ) : (
          <ul className="flex flex-col gap-1">
            {checks.map((check, i) => (
              <li key={`${i}:${check.name}`} className="flex items-center gap-2 text-xs">
                <PullRequestCheckStatusIcon status={check.status} />
                <span className="min-w-0 flex-1 truncate" title={check.description ?? check.name}>
                  {check.name}
                </span>
                <span className="shrink-0 text-muted-foreground">
                  {pullRequestCheckStatusLabel(check.status)}
                </span>
                {check.url ? (
                  <button
                    type="button"
                    className="shrink-0 text-primary hover:underline"
                    onClick={() => openLink(check.url!)}
                  >
                    Details
                  </button>
                ) : null}
              </li>
            ))}
          </ul>
        )}
      </PopoverPopup>
    </Popover>
  );
}

export const PullRequestActorAvatar = ({
  actor,
  className,
}: {
  actor: PullRequestActor | null;
  className?: string;
}) =>
  actor?.avatarUrl ? (
    <img
      aria-hidden
      alt=""
      src={actor.avatarUrl}
      loading="lazy"
      className={cn("size-4 shrink-0 rounded-full bg-muted object-cover", className)}
    />
  ) : (
    <span
      aria-hidden
      className={cn(
        "flex size-4 shrink-0 items-center justify-center rounded-full bg-muted text-[8px] font-medium text-muted-foreground",
        className,
      )}
    >
      {(actor?.login ?? "ghost").slice(0, 1).toUpperCase()}
    </span>
  );

export const PullRequestActorLabel = ({
  actor,
  className,
}: {
  actor: PullRequestActor | null;
  className?: string;
}) => {
  const login = actor?.login ?? "ghost";
  return (
    <span className={cn("flex min-w-0 items-center gap-1.5", className)} title={login}>
      <PullRequestActorAvatar actor={actor} />
      <span className="truncate">{login}</span>
    </span>
  );
};

export const PullRequestDiffStat = ({
  additions,
  deletions,
  className,
}: {
  additions: number;
  deletions: number;
  className?: string;
}) =>
  additions === 0 && deletions === 0 ? null : (
    <span className={cn("inline-flex items-baseline gap-1 tabular-nums", className)}>
      <span className="text-emerald-600 dark:text-emerald-300/90">
        +{additions.toLocaleString()}
      </span>
      <span className="text-destructive">-{deletions.toLocaleString()}</span>
    </span>
  );

export const PullRequestMetaLine = ({
  children,
  className,
}: {
  children: ReactNode;
  className?: string;
}) => (
  <span className={cn("flex min-w-0 items-center gap-1.5", className)}>
    {Children.toArray(children).flatMap((seg, i) =>
      i === 0
        ? seg
        : [
            <span
              aria-hidden
              className="shrink-0 text-muted-foreground/50"
              key={`sep:${isValidElement(seg) ? String(seg.key) : String(seg)}`}
            >
              ·
            </span>,
            seg,
          ],
    )}
  </span>
);

const Bar = ({ className }: { className?: string }) => (
  <div aria-hidden className={cn("h-3 rounded bg-muted-foreground/15", className)} />
);
const WIDTHS = ["w-3/5", "w-2/5", "w-1/2", "w-2/3", "w-1/3", "w-3/5"];
const GHOST_LABELS = {
  detail: "Loading pull request",
  people: "Loading people",
  timeline: "Loading timeline",
  conversation: "Loading pull request conversation",
} as const;

export function Ghost({
  kind,
  rows = 4,
  label,
}: {
  kind: keyof typeof GHOST_LABELS | "diff";
  rows?: number;
  label?: string;
}) {
  const aria = label ?? (kind === "diff" ? "Loading diff" : GHOST_LABELS[kind]);
  if (kind === "detail") {
    return (
      <div role="status" aria-label={aria} className="animate-ghost-pulse space-y-6 px-4 py-5">
        <div className="space-y-2">
          <Bar className="h-5 w-4/5" />
          <Bar className="w-2/5 bg-muted-foreground/10" />
        </div>
        <div className="space-y-3">
          {WIDTHS.slice(0, 4).map((w, i) => (
            <div key={i} className="flex items-center gap-3">
              <Bar className="size-3.5 rounded-full" />
              <Bar className="w-20 bg-muted-foreground/10" />
              <Bar className={w} />
            </div>
          ))}
        </div>
        <div className="space-y-2 pt-1">
          {["w-full", "w-11/12", "w-4/5", "w-2/3"].map((w) => (
            <Bar key={w} className={`${w} bg-muted-foreground/10`} />
          ))}
        </div>
      </div>
    );
  }
  if (kind === "diff") {
    return (
      <div
        role="status"
        aria-live="polite"
        aria-label={aria}
        className="animate-ghost-pulse min-h-0 flex-1 space-y-3 overflow-hidden bg-background px-3 py-2"
      >
        {["w-1/2 max-w-64", "w-2/3", "w-4/5", "w-3/5", "w-2/5 max-w-52"].map((w, i) => (
          <div key={i} className="flex items-center gap-3">
            <Bar className="h-2.5 w-5 shrink-0" />
            <Bar className={cn("h-2.5", w)} />
          </div>
        ))}
        <span className="sr-only">{aria}</span>
      </div>
    );
  }
  const items = Array.from({ length: rows }, (_, i) => WIDTHS[i % WIDTHS.length]);
  return (
    <div
      role="status"
      aria-label={aria}
      className={cn(
        "animate-ghost-pulse",
        kind === "people" ? "space-y-1 p-1" : kind === "timeline" ? "px-4 py-5" : "space-y-4 py-2",
      )}
    >
      {kind === "timeline" ? (
        <div className="relative ml-2 border-l border-border/70 pl-5">
          {items.map((w, i) => (
            <div key={i} className="relative pb-5">
              <Bar className="absolute -left-[1.55rem] top-1 size-2 rounded-full" />
              <Bar className={cn("h-3.5", w)} />
              <Bar className="mt-1.5 w-16 bg-muted-foreground/10" />
            </div>
          ))}
        </div>
      ) : (
        items.map((w, i) =>
          kind === "people" ? (
            <div key={i} className="flex h-7 items-center gap-2 rounded-md px-2">
              <Bar className="size-4 rounded-full" />
              <Bar className={w} />
            </div>
          ) : (
            <div key={i} className="flex items-start gap-2">
              <Bar className="size-5 shrink-0 rounded-full" />
              <div className="flex-1 space-y-1.5">
                <Bar className={w} />
                <Bar className="w-full bg-muted-foreground/10" />
                <Bar className="w-3/4 bg-muted-foreground/10" />
              </div>
            </div>
          ),
        )
      )}
    </div>
  );
}

export const UnavailableState = ({
  title,
  error,
  onRetry,
  page = false,
  compact = false,
}: {
  title: string;
  error: string;
  onRetry?: () => void;
  page?: boolean;
  compact?: boolean;
}) => (
  <div
    className={cn(
      "flex flex-col items-center justify-center text-center",
      page
        ? "min-w-0 flex-1 gap-5 px-4 py-16 text-balance"
        : cn("gap-2", compact ? "py-3" : "min-h-48 px-4 py-10"),
    )}
  >
    {page ? (
      <div className="flex size-9 items-center justify-center rounded-md border bg-card text-foreground shadow-sm">
        <GitPullRequestIcon className="size-4.5" />
      </div>
    ) : null}
    <div className={page ? "flex max-w-sm flex-col items-center" : undefined}>
      <p
        className={
          page ? "font-heading text-xl font-semibold" : "text-sm font-medium text-foreground"
        }
      >
        {title}
      </p>
      <p
        className={
          page ? "mt-1 text-sm text-muted-foreground" : "max-w-md text-xs text-muted-foreground"
        }
      >
        {error}
      </p>
    </div>
    {onRetry ? (
      <Button size="sm" variant="outline" onClick={onRetry}>
        <RefreshCwIcon aria-hidden className="size-3.5" />
        Retry
      </Button>
    ) : null}
  </div>
);
