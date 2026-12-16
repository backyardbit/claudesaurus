export type LimitProvider = "claude" | "codex" | "antigravity" | "grok" | "cursor";

export const LIMIT_PROVIDERS: readonly LimitProvider[] = [
  "claude",
  "codex",
  "antigravity",
  "grok",
  "cursor",
];

export const LIMIT_PROVIDER_META = {
  claude: { label: "Claude Code", logo: "claude", color: "var(--magenta)" },
  codex: { label: "Codex", logo: "codex", color: "var(--cyan)" },
  antigravity: { label: "Antigravity", logo: "antigravity", color: "var(--green)" },
  grok: { label: "Grok", logo: "grok", color: "var(--blue)" },
  cursor: { label: "Cursor", logo: "cursor", color: "var(--yellow)" },
} satisfies Record<LimitProvider, { label: string; logo: string; color: string }>;

export type LimitWindowKind = "session" | "weekly" | "monthly" | "other";

export type LimitWindow = {
  id: string;
  kind: LimitWindowKind;
  label: string;
  usedPercent: number;
  resetsAt?: string;
  windowDurationMins?: number;
  description?: string;
};

export type ResetCreditOption = {
  creditId: string;
  label: string;
  description: string;
  availableCount: number;
  expiresAt?: string;
};

export type ResetCredits = {
  availableCount: number;
  nextExpiresAt?: string;
  options?: ResetCreditOption[];
};

export type LimitUnavailable = {
  reason: "unsupported" | "probeFailed";
  message?: string;
};

export type ProviderLimits = {
  provider: LimitProvider;
  label: string;
  email?: string;
  plan?: string;
  checkedAt: string;
  windows: LimitWindow[];
  zeroSpendCap?: boolean;
  resetCredits?: ResetCredits;
  unavailable?: LimitUnavailable;
};

export type UsageLimitsReport = {
  checkedAt: string;
  refreshing: boolean;
  providers: ProviderLimits[];
};
