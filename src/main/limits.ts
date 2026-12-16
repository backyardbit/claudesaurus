import { execFile } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { promisify } from "node:util";
import { z } from "zod";
import {
  LIMIT_PROVIDER_META,
  type LimitProvider,
  type LimitWindow,
  type LimitWindowKind,
  type ProviderLimits,
  type ResetCreditOption,
  type ResetCredits,
  type UsageLimitsReport,
} from "../shared/limits";

const run = promisify(execFile);

const FRESH_TTL_MS = 60_000;
const PROBE_TIMEOUT_MS = 8_000;
const WEEKLY_MINS = 10_080;
const MONTHLY_MINS = 40_320;
const SESSION_MINS = 300;

const LimitWindowSchema = z.object({
  id: z.string(),
  kind: z.enum(["session", "weekly", "monthly", "other"]),
  label: z.string(),
  usedPercent: z.number(),
  resetsAt: z.string().optional(),
  windowDurationMins: z.number().optional(),
  description: z.string().optional(),
});

const ResetCreditOptionSchema = z.object({
  creditId: z.string(),
  label: z.string(),
  description: z.string(),
  availableCount: z.number(),
  expiresAt: z.string().optional(),
});

const ResetCreditsSchema = z.object({
  availableCount: z.number(),
  nextExpiresAt: z.string().optional(),
  options: z.array(ResetCreditOptionSchema).optional(),
});

const ProviderLimitsSchema = z.object({
  provider: z.enum(["claude", "codex", "antigravity", "grok", "cursor"]),
  label: z.string(),
  email: z.string().optional(),
  plan: z.string().optional(),
  checkedAt: z.string(),
  windows: z.array(LimitWindowSchema),
  zeroSpendCap: z.boolean().optional(),
  resetCredits: ResetCreditsSchema.optional(),
  unavailable: z
    .object({
      reason: z.enum(["unsupported", "probeFailed"]),
      message: z.string().optional(),
    })
    .optional(),
});

const DiskCacheSchema = z.object({
  version: z.literal(1),
  checkedAt: z.string(),
  savedAt: z.number(),
  providers: z.array(ProviderLimitsSchema),
});

function parseJsonWith<T>(text: string, schema: z.ZodType<T>): T | null {
  try {
    const parsed = schema.safeParse(JSON.parse(text));
    return parsed.success ? parsed.data : null;
  } catch {
    return null;
  }
}

function clampPercent(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.max(0, Math.min(100, Math.round(value * 10) / 10));
}

function isoFromString(value: string | null | undefined): string | undefined {
  if (!value) return undefined;
  const ms = Date.parse(value);
  if (!Number.isFinite(ms) || ms <= 0) return undefined;
  return new Date(ms).toISOString();
}

function isoFromEpochSeconds(value: number | null | undefined): string | undefined {
  if (value === null || value === undefined || !Number.isFinite(value) || value <= 0) {
    return undefined;
  }
  return new Date(value * 1000).toISOString();
}

function kindForDuration(mins: number): LimitWindowKind {
  if (mins >= MONTHLY_MINS) return "monthly";
  if (mins >= WEEKLY_MINS) return "weekly";
  return "session";
}

function labelForKind(kind: LimitWindowKind): string {
  if (kind === "session") return "Session";
  if (kind === "weekly") return "Weekly";
  if (kind === "monthly") return "Monthly";
  return "Limit";
}

const KIND_ORDER = {
  session: 0,
  weekly: 1,
  monthly: 2,
  other: 3,
} satisfies Record<LimitWindowKind, number>;

function sortWindows(windows: LimitWindow[]): LimitWindow[] {
  return [...windows].sort((a, b) => KIND_ORDER[a.kind] - KIND_ORDER[b.kind]);
}

function makeProviderBase(
  provider: LimitProvider,
  checkedAt: string,
  meta: { email?: string; plan?: string },
): ProviderLimits {
  const result: ProviderLimits = {
    provider,
    label: LIMIT_PROVIDER_META[provider].label,
    checkedAt,
    windows: [],
  };
  if (meta.email) result.email = meta.email;
  if (meta.plan) result.plan = meta.plan;
  return result;
}

function makeWindow(
  id: string,
  kind: LimitWindowKind,
  label: string,
  usedPercent: number,
  extra: { resetsAt?: string; windowDurationMins?: number; description?: string },
): LimitWindow {
  const win: LimitWindow = {
    id,
    kind,
    label,
    usedPercent: clampPercent(usedPercent),
  };
  if (extra.resetsAt) win.resetsAt = extra.resetsAt;
  if (extra.windowDurationMins && extra.windowDurationMins > 0) {
    win.windowDurationMins = extra.windowDurationMins;
  }
  if (extra.description) win.description = extra.description;
  return win;
}

const ClaudeCredentialsSchema = z.object({
  claudeAiOauth: z.object({
    accessToken: z.string().min(1),
    expiresAt: z.number().optional(),
    subscriptionType: z.string().optional(),
  }),
});

const ClaudeAccountFileSchema = z.object({
  oauthAccount: z
    .object({
      emailAddress: z.string().optional(),
      planDisplayName: z.string().optional(),
      organizationRateLimitTier: z.string().optional(),
    })
    .optional(),
});

const ClaudeWindowSchema = z
  .object({
    utilization: z.number().nullable().optional(),
    utilization_precise: z.number().nullable().optional(),
    resets_at: z.string().nullable().optional(),
  })
  .nullable()
  .optional();

const ClaudeScopedLimitSchema = z.object({
  kind: z.string().optional(),
  percent: z.number().nullable().optional(),
  percent_precise: z.number().nullable().optional(),
  resets_at: z.string().nullable().optional(),
  scope: z
    .object({
      model: z
        .object({
          display_name: z.string().optional(),
        })
        .nullable()
        .optional(),
    })
    .nullable()
    .optional(),
});

const ClaudeGrantSchema = z.object({
  id: z.string(),
  type: z.string().optional(),
  gives_back_weekly: z.boolean().optional(),
  clears: z.array(z.string()).optional(),
  paused: z.boolean().optional(),
  usable_now: z.boolean().optional(),
  resets_left: z.number().optional(),
  ends_at: z.string().nullable().optional(),
});

const ClaudeUsageResponseSchema = z.object({
  five_hour: ClaudeWindowSchema,
  seven_day: ClaudeWindowSchema,
  seven_day_opus: ClaudeWindowSchema,
  seven_day_sonnet: ClaudeWindowSchema,
  limits: z.array(ClaudeScopedLimitSchema).nullable().optional(),
  spend: z
    .object({
      enabled: z.boolean().optional(),
      used: z
        .object({
          amount_minor: z.number(),
          currency: z.string(),
          exponent: z.number(),
        })
        .nullable()
        .optional(),
      limit: z
        .object({
          amount_minor: z.number(),
          currency: z.string(),
          exponent: z.number(),
        })
        .nullable()
        .optional(),
    })
    .nullable()
    .optional(),
  extra_usage: z
    .object({
      is_enabled: z.boolean().optional(),
      monthly_limit: z.number().nullable().optional(),
      used_credits: z.number().nullable().optional(),
      utilization: z.number().nullable().optional(),
    })
    .nullable()
    .optional(),
  cedar_ember: z
    .object({
      eligible: z.boolean().optional(),
      next_grant_id: z.string().nullable().optional(),
      grants: z.array(ClaudeGrantSchema).nullable().optional(),
    })
    .nullable()
    .optional(),
});

const CLAUDE_GRANT_META = {
  session: {
    label: "5-hour reset",
    description: "Refills your current 5-hour session limit.",
  },
  weekly: {
    label: "Weekly reset",
    description: "Refills your current weekly limit.",
  },
  fable: {
    label: "Weekly credit",
    description: "Gives back what you used on your weekly limit.",
  },
  full: {
    label: "Full reset",
    description: "Refills your 5-hour and weekly limits.",
  },
} satisfies Record<string, { label: string; description: string }>;

function claudeGrantKind(grant: z.infer<typeof ClaudeGrantSchema>) {
  if (grant.gives_back_weekly) return "fable" as const;
  if (grant.type === "session" || grant.type === "weekly" || grant.type === "full") {
    return grant.type;
  }
  const clears = grant.clears ?? [];
  const clearsSession = clears.includes("five_hour");
  const clearsOther = clears.some((c) => c !== "five_hour");
  if (clearsSession && !clearsOther) return "session" as const;
  if (clearsOther && !clearsSession) return "weekly" as const;
  return "full" as const;
}

function parseClaudeResetCredits(
  cedar: z.infer<typeof ClaudeUsageResponseSchema>["cedar_ember"],
  nowMs: number,
): ResetCredits | undefined {
  if (!cedar?.eligible || !cedar.grants) return undefined;
  const usable = cedar.grants.filter((g) => {
    if (g.paused || !g.usable_now) return false;
    if (!g.ends_at) return true;
    const ms = Date.parse(g.ends_at);
    return Number.isFinite(ms) && ms > nowMs;
  });
  const nextGrant = usable.find((g) => g.id === cedar.next_grant_id);
  const grouped = new Map<string, z.infer<typeof ClaudeGrantSchema>[]>();
  for (const grant of usable) {
    if (!grant.resets_left) continue;
    const kind = claudeGrantKind(grant);
    const list = grouped.get(kind);
    if (list) list.push(grant);
    else grouped.set(kind, [grant]);
  }
  const options: ResetCreditOption[] = [];
  for (const kind of ["session", "weekly", "fable", "full"] as const) {
    const list = grouped.get(kind);
    const first = list?.[0];
    if (!list || !first) continue;
    const meta = CLAUDE_GRANT_META[kind];
    const expiresAt = isoFromString(first.ends_at);
    const opt: ResetCreditOption = {
      creditId: first.id,
      label: meta.label,
      description: meta.description,
      availableCount: list.reduce((sum, item) => sum + (item.resets_left ?? 0), 0),
    };
    if (expiresAt) opt.expiresAt = expiresAt;
    options.push(opt);
  }
  const availableCount = nextGrant
    ? usable.reduce((sum, item) => sum + (item.resets_left ?? 0), 0)
    : 0;
  const nextExpiresAt = isoFromString(nextGrant?.ends_at);
  const result: ResetCredits = { availableCount };
  if (nextExpiresAt) result.nextExpiresAt = nextExpiresAt;
  if (nextGrant && options.length > 0) result.options = options;
  return result;
}

function percentFromAmounts(
  used: number | null | undefined,
  limit: number | null | undefined,
): number | undefined {
  if (used === null || used === undefined || limit === null || limit === undefined) {
    return undefined;
  }
  if (!Number.isFinite(used) || !Number.isFinite(limit) || used < 0 || limit <= 0) {
    return undefined;
  }
  const pct = (used / limit) * 100;
  return Number.isFinite(pct) ? clampPercent(pct) : undefined;
}

function claudePlanName(
  planDisplayName: string | undefined,
  subscriptionType: string | undefined,
): string {
  if (planDisplayName?.trim()) return planDisplayName.trim();
  const normalized = subscriptionType?.trim().toLowerCase();
  if (normalized === "max") return "Claude Max";
  if (normalized === "pro") return "Claude Pro";
  if (normalized === "team") return "Claude Team";
  if (normalized === "enterprise") return "Claude Enterprise";
  return "Claude Subscription";
}

export function parseClaudeLimits(
  bodyText: string,
  meta: { email?: string; plan?: string },
  checkedAt: string,
): ProviderLimits {
  const result = makeProviderBase("claude", checkedAt, meta);
  const data = parseJsonWith(bodyText, ClaudeUsageResponseSchema);
  if (!data) {
    result.unavailable = { reason: "probeFailed", message: "Could not read Claude limits." };
    return result;
  }
  const seen = new Set<string>();
  const pushWindow = (win: LimitWindow) => {
    if (seen.has(win.id)) return;
    seen.add(win.id);
    result.windows.push(win);
  };

  if (data.five_hour) {
    const pct = data.five_hour.utilization ?? data.five_hour.utilization_precise;
    if (pct !== null && pct !== undefined && Number.isFinite(pct)) {
      pushWindow(
        makeWindow("five_hour", "session", "Session", pct, {
          windowDurationMins: SESSION_MINS,
          resetsAt: isoFromString(data.five_hour.resets_at),
        }),
      );
    }
  }

  if (data.seven_day) {
    const pct = data.seven_day.utilization ?? data.seven_day.utilization_precise;
    if (pct !== null && pct !== undefined && Number.isFinite(pct)) {
      pushWindow(
        makeWindow("seven_day", "weekly", "Weekly", pct, {
          windowDurationMins: WEEKLY_MINS,
          resetsAt: isoFromString(data.seven_day.resets_at),
        }),
      );
    }
  }

  for (const item of data.limits ?? []) {
    if (item.kind !== "weekly_scoped") continue;
    const displayName = item.scope?.model?.display_name?.trim();
    const pct = item.percent ?? item.percent_precise;
    if (!displayName || pct === null || pct === undefined || !Number.isFinite(pct)) continue;
    const slug = displayName.toLowerCase().replace(/[^a-z0-9]+/g, "_");
    pushWindow(
      makeWindow(`seven_day_${slug}`, "weekly", displayName, pct, {
        windowDurationMins: WEEKLY_MINS,
        resetsAt: isoFromString(item.resets_at),
      }),
    );
  }

  const namedScoped: readonly [string, string, typeof data.seven_day_opus][] = [
    ["seven_day_opus", "Opus", data.seven_day_opus],
    ["seven_day_sonnet", "Sonnet", data.seven_day_sonnet],
  ];
  for (const [id, label, entry] of namedScoped) {
    const pct = entry?.utilization ?? entry?.utilization_precise;
    if (pct === null || pct === undefined || !Number.isFinite(pct)) continue;
    pushWindow(
      makeWindow(id, "weekly", label, pct, {
        windowDurationMins: WEEKLY_MINS,
        resetsAt: isoFromString(entry?.resets_at),
      }),
    );
  }

  let spendPercent: number | undefined;
  if (
    data.spend?.enabled &&
    data.spend.used &&
    data.spend.limit &&
    data.spend.used.currency.trim().length > 0 &&
    data.spend.used.currency.trim() === data.spend.limit.currency.trim() &&
    data.spend.used.exponent === data.spend.limit.exponent
  ) {
    spendPercent = percentFromAmounts(data.spend.used.amount_minor, data.spend.limit.amount_minor);
  }
  if (spendPercent === undefined && data.extra_usage?.is_enabled === true) {
    const fromCredits = percentFromAmounts(
      data.extra_usage.used_credits,
      data.extra_usage.monthly_limit,
    );
    const candidate = fromCredits ?? data.extra_usage.utilization ?? undefined;
    if (candidate !== undefined && Number.isFinite(candidate) && candidate >= 0) {
      spendPercent = clampPercent(candidate);
    }
  }
  if (spendPercent !== undefined) {
    pushWindow(makeWindow("monthly_spend", "monthly", "Monthly spend", spendPercent, {}));
  }

  if (data.extra_usage?.is_enabled === true && data.extra_usage.monthly_limit === 0) {
    result.zeroSpendCap = true;
  }
  const resetCredits = parseClaudeResetCredits(data.cedar_ember, Date.parse(checkedAt));
  if (resetCredits) result.resetCredits = resetCredits;

  return result;
}

async function readClaudeCredentialsText(): Promise<string | null> {
  if (process.platform === "darwin") {
    const fromKeychain = await run(
      "security",
      ["find-generic-password", "-s", "Claude Code-credentials", "-w"],
      { timeout: 3000 },
    ).then(
      (found) => found.stdout,
      () => null,
    );
    if (fromKeychain) return fromKeychain;
  }
  const dir = process.env.CLAUDE_CONFIG_DIR ?? path.join(os.homedir(), ".claude");
  return fs.promises.readFile(path.join(dir, ".credentials.json"), "utf8").catch(() => null);
}

async function probeClaude(checkedAt: string): Promise<ProviderLimits | null> {
  const credentialsText = await readClaudeCredentialsText();
  if (!credentialsText) return null;
  const creds = parseJsonWith(credentialsText, ClaudeCredentialsSchema);
  if (!creds) return null;

  const accountPath = process.env.CLAUDE_CONFIG_DIR
    ? path.join(process.env.CLAUDE_CONFIG_DIR, ".claude.json")
    : path.join(os.homedir(), ".claude.json");
  const accountText = await fs.promises.readFile(accountPath, "utf8").catch(() => "");
  const account = accountText ? parseJsonWith(accountText, ClaudeAccountFileSchema) : null;
  const email = account?.oauthAccount?.emailAddress?.trim();
  const plan = claudePlanName(
    account?.oauthAccount?.planDisplayName,
    creds.claudeAiOauth.subscriptionType,
  );

  const { accessToken, expiresAt } = creds.claudeAiOauth;
  if (expiresAt !== undefined && expiresAt <= Date.now()) {
    const expired = makeProviderBase("claude", checkedAt, { email, plan });
    expired.unavailable = {
      reason: "probeFailed",
      message: "Claude sign-in expired. Run `claude` to renew.",
    };
    return expired;
  }

  try {
    const response = await fetch("https://api.anthropic.com/api/oauth/usage?cedar_ember=1", {
      headers: {
        Authorization: `Bearer ${accessToken}`,
        "anthropic-beta": "oauth-2025-04-20",
        "User-Agent": "claude-cli/2.1.76 (external, cli)",
      },
      signal: AbortSignal.timeout(PROBE_TIMEOUT_MS),
    });
    if (response.status === 401 || response.status === 403) {
      const expired = makeProviderBase("claude", checkedAt, { email, plan });
      expired.unavailable = {
        reason: "probeFailed",
        message: "Claude sign-in expired. Run `claude` to renew.",
      };
      return expired;
    }
    if (!response.ok) {
      const failed = makeProviderBase("claude", checkedAt, { email, plan });
      failed.unavailable = {
        reason: "probeFailed",
        message: `Could not read Claude limits (HTTP ${response.status}).`,
      };
      return failed;
    }
    return parseClaudeLimits(await response.text(), { email, plan }, checkedAt);
  } catch {
    const failed = makeProviderBase("claude", checkedAt, { email, plan });
    failed.unavailable = {
      reason: "probeFailed",
      message: "Could not reach Claude limits endpoint.",
    };
    return failed;
  }
}

const CodexAuthSchema = z.object({
  tokens: z
    .object({
      access_token: z.string().min(1),
      id_token: z.string().optional(),
      account_id: z.string().optional(),
    })
    .optional(),
});

const CodexJwtPayloadSchema = z.object({
  email: z.string().optional(),
  "https://api.openai.com/auth": z
    .object({
      chatgpt_plan_type: z.string().optional(),
      chatgpt_account_id: z.string().optional(),
    })
    .optional(),
});

const CodexWindowSchema = z
  .object({
    used_percent: z.number(),
    limit_window_seconds: z.number().nullable().optional(),
    reset_after_seconds: z.number().nullable().optional(),
    reset_at: z.number().nullable().optional(),
  })
  .nullable()
  .optional();

const CodexUsageResponseSchema = z.object({
  email: z.string().nullable().optional(),
  plan_type: z.string().nullable().optional(),
  rate_limit: z
    .object({
      primary_window: CodexWindowSchema,
      secondary_window: CodexWindowSchema,
    })
    .nullable()
    .optional(),
  rate_limit_reset_credits: z
    .object({
      available_count: z.number().optional(),
      credits: z
        .array(
          z.object({
            status: z.string().optional(),
            expires_at: z.number().nullable().optional(),
          }),
        )
        .nullable()
        .optional(),
    })
    .nullable()
    .optional(),
});

export type CodexJwtMeta = {
  email?: string;
  planType?: string;
  accountId?: string;
};

export function codexPlanLabel(planType: string | null | undefined): string | undefined {
  switch (planType) {
    case "free":
      return "ChatGPT Free Subscription";
    case "go":
      return "ChatGPT Go Subscription";
    case "plus":
      return "ChatGPT Plus Subscription";
    case "pro":
      return "ChatGPT Pro 200 Subscription";
    case "prolite":
      return "ChatGPT Pro 100 Subscription";
    case "promax":
      return "ChatGPT Pro 500 Subscription";
    case "self_serve_business_prolite":
      return "ChatGPT Business Premium Subscription";
    case "team":
    case "self_serve_business_usage_based":
    case "business":
      return "ChatGPT Business Subscription";
    case "ent26":
    case "enterprise_cbp_automation":
    case "enterprise_cbp_usage_based":
    case "enterprise":
      return "ChatGPT Enterprise Subscription";
    case "edu":
    case "edu_plus":
    case "edu_pro":
      return "ChatGPT Edu Subscription";
    case "unknown":
      return "ChatGPT Subscription";
    default:
      return undefined;
  }
}

export function decodeCodexIdToken(token: string | undefined): CodexJwtMeta {
  if (!token) return {};
  const parts = token.split(".");
  if (parts.length < 2 || !parts[1]) return {};
  try {
    const decoded = Buffer.from(parts[1], "base64url").toString("utf8");
    const parsed = parseJsonWith(decoded, CodexJwtPayloadSchema);
    if (!parsed) return {};
    const auth = parsed["https://api.openai.com/auth"];
    const meta: CodexJwtMeta = {};
    if (parsed.email) meta.email = parsed.email;
    if (auth?.chatgpt_plan_type) meta.planType = auth.chatgpt_plan_type;
    if (auth?.chatgpt_account_id) meta.accountId = auth.chatgpt_account_id;
    return meta;
  } catch {
    return {};
  }
}

export function parseCodexLimits(
  bodyText: string,
  fallback: CodexJwtMeta,
  checkedAt: string,
): ProviderLimits {
  const data = parseJsonWith(bodyText, CodexUsageResponseSchema);
  if (!data) {
    const failed = makeProviderBase("codex", checkedAt, {
      email: fallback.email,
      plan: codexPlanLabel(fallback.planType),
    });
    failed.unavailable = { reason: "probeFailed", message: "Could not read Codex limits." };
    return failed;
  }
  const planType = data.plan_type ?? fallback.planType;
  const plan = codexPlanLabel(planType);
  const email = data.email?.trim() || fallback.email;
  const result = makeProviderBase("codex", checkedAt, { email, plan });
  const isFreeOrGo = planType === "free" || planType === "go";
  const nowMs = Date.parse(checkedAt);

  const pairs: readonly [string, z.infer<typeof CodexWindowSchema>, number][] = [
    ["primary", data.rate_limit?.primary_window, isFreeOrGo ? MONTHLY_MINS : SESSION_MINS],
    ["secondary", data.rate_limit?.secondary_window, WEEKLY_MINS],
  ];
  const windows: LimitWindow[] = [];
  for (const [id, win, defaultMins] of pairs) {
    if (!win || !Number.isFinite(win.used_percent)) continue;
    const mins =
      win.limit_window_seconds && win.limit_window_seconds > 0
        ? Math.round(win.limit_window_seconds / 60)
        : defaultMins;
    const kind = kindForDuration(mins);
    const resetsAt =
      isoFromEpochSeconds(win.reset_at) ??
      (win.reset_after_seconds && win.reset_after_seconds > 0 && Number.isFinite(nowMs)
        ? new Date(nowMs + win.reset_after_seconds * 1000).toISOString()
        : undefined);
    windows.push(
      makeWindow(id, kind, labelForKind(kind), win.used_percent, {
        windowDurationMins: mins,
        resetsAt,
      }),
    );
  }
  result.windows = sortWindows(windows);

  const creditsData = data.rate_limit_reset_credits;
  if (creditsData && creditsData.available_count !== undefined) {
    const expiryTimes = (creditsData.credits ?? [])
      .filter((c) => c.status === "available")
      .map((c) => c.expires_at)
      .filter((v): v is number => v !== null && v !== undefined && Number.isFinite(v) && v > 0);
    const nextExpiresAt =
      expiryTimes.length > 0 ? isoFromEpochSeconds(Math.min(...expiryTimes)) : undefined;
    const credits: ResetCredits = {
      availableCount: Math.max(0, creditsData.available_count),
    };
    if (nextExpiresAt) credits.nextExpiresAt = nextExpiresAt;
    result.resetCredits = credits;
  }

  return result;
}

async function probeCodex(checkedAt: string): Promise<ProviderLimits | null> {
  const codexHome = process.env.CODEX_HOME ?? path.join(os.homedir(), ".codex");
  const text = await fs.promises
    .readFile(path.join(codexHome, "auth.json"), "utf8")
    .catch(() => "");
  if (!text) return null;
  const auth = parseJsonWith(text, CodexAuthSchema);
  if (!auth?.tokens) return null;

  const { access_token: accessToken, id_token: idToken, account_id: authAccountId } = auth.tokens;
  const jwtMeta = decodeCodexIdToken(idToken);
  const accountId = authAccountId ?? jwtMeta.accountId;

  const headers = new Headers({
    Authorization: `Bearer ${accessToken}`,
    "Content-Type": "application/json",
    "OpenAI-Beta": "codex-1",
    Originator: "Codex Desktop",
  });
  if (accountId) headers.set("Chatgpt-Account-Id", accountId);

  try {
    const response = await fetch("https://chatgpt.com/backend-api/wham/usage", {
      headers,
      signal: AbortSignal.timeout(PROBE_TIMEOUT_MS),
    });
    if (response.status === 401 || response.status === 403) {
      const expired = makeProviderBase("codex", checkedAt, {
        email: jwtMeta.email,
        plan: codexPlanLabel(jwtMeta.planType),
      });
      expired.unavailable = {
        reason: "probeFailed",
        message: "Codex sign-in expired. Run `codex login` to renew.",
      };
      return expired;
    }
    if (!response.ok) {
      const failed = makeProviderBase("codex", checkedAt, {
        email: jwtMeta.email,
        plan: codexPlanLabel(jwtMeta.planType),
      });
      failed.unavailable = {
        reason: "probeFailed",
        message: `Could not read Codex limits (HTTP ${response.status}).`,
      };
      return failed;
    }
    return parseCodexLimits(await response.text(), jwtMeta, checkedAt);
  } catch {
    const failed = makeProviderBase("codex", checkedAt, {
      email: jwtMeta.email,
      plan: codexPlanLabel(jwtMeta.planType),
    });
    failed.unavailable = {
      reason: "probeFailed",
      message: "Could not reach Codex limits endpoint.",
    };
    return failed;
  }
}

const AntigravityBucketSchema = z.object({
  id: z.string(),
  name: z.string().optional(),
  window: z.string().optional(),
  remaining_fraction: z.number().optional(),
  reset_time: z.string().optional(),
});

const AntigravityOutputSchema = z.object({
  status: z.string(),
  command: z.object({
    name: z.literal("usage"),
    data: z.object({
      groups: z.array(
        z.object({
          name: z.string().optional(),
          buckets: z.array(AntigravityBucketSchema).optional(),
        }),
      ),
    }),
  }),
});

const ANTIGRAVITY_WINDOWS = {
  "5h": { kind: "session", label: "Session", mins: SESSION_MINS },
  weekly: { kind: "weekly", label: "Weekly", mins: WEEKLY_MINS },
} satisfies Record<string, { kind: LimitWindowKind; label: string; mins: number }>;

export function parseAntigravityLimits(stdout: string, checkedAt: string): ProviderLimits | null {
  const data = parseJsonWith(stdout.trim(), AntigravityOutputSchema);
  if (data?.status !== "SUCCESS") return null;
  const windows: LimitWindow[] = [];
  for (const group of data.command.data.groups) {
    const cleanGroup = group.name?.trim().replace(/^(gemini|claude and gpt)\s+models$/i, "$1");
    const groupWindows: LimitWindow[] = [];
    for (const bucket of group.buckets ?? []) {
      const rem = bucket.remaining_fraction;
      if (rem === undefined || !Number.isFinite(rem)) continue;
      const spec =
        bucket.window === "5h"
          ? ANTIGRAVITY_WINDOWS["5h"]
          : bucket.window === "weekly"
            ? ANTIGRAVITY_WINDOWS.weekly
            : undefined;
      const groupName =
        cleanGroup ||
        (bucket.id.startsWith("gemini-")
          ? "Gemini"
          : bucket.id.startsWith("3p-")
            ? "Claude and GPT"
            : "Antigravity");
      const label =
        spec && groupName.toLowerCase() === "gemini"
          ? spec.label
          : `${groupName} ${spec?.kind ?? (bucket.name?.trim() || "quota")}`;
      groupWindows.push(
        makeWindow(bucket.id, spec?.kind ?? "other", label, (1 - rem) * 100, {
          resetsAt: isoFromString(bucket.reset_time),
          windowDurationMins: spec?.mins,
        }),
      );
    }
    windows.push(...sortWindows(groupWindows));
  }
  if (windows.length === 0) return null;
  const result = makeProviderBase("antigravity", checkedAt, {});
  result.windows = windows;
  return result;
}

function compareSemver(a: string, b: string): number {
  const pa = a.split(".").map(Number);
  const pb = b.split(".").map(Number);
  const len = Math.max(pa.length, pb.length);
  for (let i = 0; i < len; i += 1) {
    const diff = (pa[i] ?? 0) - (pb[i] ?? 0);
    if (diff !== 0) return diff;
  }
  return a.localeCompare(b);
}

async function findAntigravityBinary(): Promise<string | null> {
  const cacheBase = path.join(os.homedir(), ".cache", "claudesaurus", "agents", "antigravity-acp");
  const versions = await fs.promises.readdir(cacheBase).catch(() => []);
  const sorted = [...versions].sort((a, b) => compareSemver(b, a));
  for (const version of sorted) {
    const candidate = path.join(cacheBase, version, "antigravity");
    const ok = await fs.promises
      .access(candidate, fs.constants.X_OK)
      .then(() => true)
      .catch(() => false);
    if (ok) return candidate;
  }
  return run("which", ["agy"], { timeout: 2000 }).then(
    (res) => res.stdout.trim() || null,
    () => null,
  );
}

async function probeAntigravity(checkedAt: string): Promise<ProviderLimits | null> {
  const bin = await findAntigravityBinary();
  if (!bin) return null;
  try {
    const { stdout } = await run(bin, ["usage", "--json"], {
      timeout: PROBE_TIMEOUT_MS,
      maxBuffer: 262_144,
    });
    return parseAntigravityLimits(stdout, checkedAt);
  } catch {
    return null;
  }
}

const GrokAuthEntrySchema = z.object({
  key: z.string().min(1).optional(),
  access_token: z.string().min(1).optional(),
  email: z.string().optional(),
});

const GrokAuthMapSchema = z.record(z.string(), GrokAuthEntrySchema);

const GrokBillingResponseSchema = z.object({
  config: z
    .object({
      creditUsagePercent: z.number().optional(),
      currentPeriod: z
        .object({
          type: z.string().optional(),
          start: z.string().optional(),
          end: z.string().optional(),
        })
        .optional(),
    })
    .optional(),
});

export function parseGrokLimits(
  bodyText: string,
  email: string | undefined,
  checkedAt: string,
): ProviderLimits | null {
  const data = parseJsonWith(bodyText, GrokBillingResponseSchema);
  if (!data) return null;
  const period = data.config?.currentPeriod;
  const rawType = period?.type?.replace(/^USAGE_PERIOD_TYPE_/, "");
  const kind: LimitWindowKind =
    rawType === "WEEKLY" ? "weekly" : rawType === "MONTHLY" ? "monthly" : "other";
  const startMs = period?.start ? Date.parse(period.start) : Number.NaN;
  const endMs = period?.end ? Date.parse(period.end) : Number.NaN;
  const mins =
    Number.isFinite(startMs) && Number.isFinite(endMs) && endMs > startMs
      ? Math.round((endMs - startMs) / 60_000)
      : 0;
  let used = data.config?.creditUsagePercent;
  if (used === undefined && (kind === "weekly" || kind === "monthly") && startMs < endMs) {
    used = 0;
  }
  if (used === undefined || !Number.isFinite(used)) return null;
  const result = makeProviderBase("grok", checkedAt, { email });
  const label = kind === "weekly" ? "Weekly" : kind === "monthly" ? "Monthly" : "Subscription";
  result.windows = [
    makeWindow("subscription", kind, label, used, {
      resetsAt: isoFromString(period?.end),
      windowDurationMins: mins,
    }),
  ];
  return result;
}

async function probeGrok(checkedAt: string): Promise<ProviderLimits | null> {
  const text = await fs.promises
    .readFile(path.join(os.homedir(), ".grok", "auth.json"), "utf8")
    .catch(() => "");
  if (!text) return null;
  const map = parseJsonWith(text, GrokAuthMapSchema);
  if (!map) return null;
  const entry = Object.values(map).find((item) => item.access_token || item.key);
  const token = entry?.access_token ?? entry?.key;
  if (!token) return null;
  try {
    const response = await fetch("https://cli-chat-proxy.grok.com/v1/billing?format=credits", {
      headers: {
        Authorization: `Bearer ${token}`,
        "x-xai-token-auth": "xai-grok-cli",
        "x-grok-client-version": "0.1.0",
        "User-Agent": "grok-cli/0.1.0",
      },
      signal: AbortSignal.timeout(PROBE_TIMEOUT_MS),
    });
    if (!response.ok) return null;
    return parseGrokLimits(await response.text(), entry?.email, checkedAt);
  } catch {
    return null;
  }
}

const CursorUsageResponseSchema = z.object({
  billingCycleStart: z.union([z.number(), z.string()]).optional(),
  billingCycleEnd: z.union([z.number(), z.string()]).optional(),
  planUsage: z
    .object({
      totalPercentUsed: z.number().optional(),
      autoPercentUsed: z.number().optional(),
      apiPercentUsed: z.number().optional(),
    })
    .optional(),
});

const CURSOR_WINDOWS: readonly {
  id: "totalPercentUsed" | "autoPercentUsed" | "apiPercentUsed";
  label: string;
  description: string;
}[] = [
  {
    id: "totalPercentUsed",
    label: "Overall",
    description: "All usage on your plan this billing cycle.",
  },
  {
    id: "autoPercentUsed",
    label: "Cursor Models",
    description: "Grok, Composer, and Auto use this allowance.",
  },
  {
    id: "apiPercentUsed",
    label: "Other Models",
    description: "Usage allowance for third-party models such as Claude, GPT, and Gemini.",
  },
];

export function parseCursorLimits(bodyText: string, checkedAt: string): ProviderLimits | null {
  const data = parseJsonWith(bodyText, CursorUsageResponseSchema);
  if (!data?.planUsage) return null;
  const endMs = Number(data.billingCycleEnd);
  const startMs = Number(data.billingCycleStart);
  const resetsAt = Number.isFinite(endMs) && endMs > 0 ? new Date(endMs).toISOString() : undefined;
  const mins =
    resetsAt && Number.isFinite(startMs) && startMs > 0 && endMs > startMs
      ? Math.round((endMs - startMs) / 60_000)
      : 0;
  const windows: LimitWindow[] = [];
  for (const spec of CURSOR_WINDOWS) {
    const used = data.planUsage[spec.id];
    if (used === undefined || !Number.isFinite(used)) continue;
    windows.push(
      makeWindow(spec.id, "monthly", spec.label, used, {
        description: spec.description,
        resetsAt,
        windowDurationMins: mins,
      }),
    );
  }
  if (windows.length === 0) return null;
  const result = makeProviderBase("cursor", checkedAt, {});
  result.windows = windows;
  return result;
}

async function probeCursor(checkedAt: string): Promise<ProviderLimits | null> {
  const token = process.env.CURSOR_AUTH_TOKEN?.trim();
  if (!token) return null;
  const endpoint = (process.env.CURSOR_API_ENDPOINT?.trim() || "https://api2.cursor.sh").replace(
    /\/$/,
    "",
  );
  try {
    const response = await fetch(`${endpoint}/aiserver.v1.DashboardService/GetCurrentPeriodUsage`, {
      method: "POST",
      headers: {
        Authorization: `Bearer ${token}`,
        "Content-Type": "application/json",
        "connect-protocol-version": "1",
        "x-cursor-client-type": "cli",
      },
      body: "{}",
      signal: AbortSignal.timeout(PROBE_TIMEOUT_MS),
    });
    if (!response.ok) {
      const failed = makeProviderBase("cursor", checkedAt, {});
      failed.unavailable = {
        reason: "probeFailed",
        message: `Could not read Cursor limits (HTTP ${response.status}).`,
      };
      return failed;
    }
    return parseCursorLimits(await response.text(), checkedAt);
  } catch {
    const failed = makeProviderBase("cursor", checkedAt, {});
    failed.unavailable = {
      reason: "probeFailed",
      message: "Could not reach Cursor limits endpoint.",
    };
    return failed;
  }
}

function cachePath(): string {
  return path.join(os.homedir(), ".cache", "claudesaurus", "usage-limits-cache-v1.json");
}

let cachedReport: { savedAt: number; report: UsageLimitsReport } | null = null;
let diskLoaded = false;
let inFlight: Promise<UsageLimitsReport> | null = null;
let pendingSave: Promise<void> | null = null;

async function loadDiskCache(): Promise<void> {
  if (diskLoaded) return;
  diskLoaded = true;
  const text = await fs.promises.readFile(cachePath(), "utf8").catch(() => "");
  if (!text) return;
  const data = parseJsonWith(text, DiskCacheSchema);
  if (!data) return;
  cachedReport = {
    savedAt: data.savedAt,
    report: {
      checkedAt: data.checkedAt,
      refreshing: false,
      providers: data.providers,
    },
  };
}

function saveDiskCache(savedAt: number, report: UsageLimitsReport): void {
  const file = cachePath();
  const payload = JSON.stringify({
    version: 1,
    checkedAt: report.checkedAt,
    savedAt,
    providers: report.providers,
  });
  const tmp = `${file}.${process.pid}.tmp`;
  pendingSave = fs.promises
    .mkdir(path.dirname(file), { recursive: true })
    .then(() => fs.promises.writeFile(tmp, payload, { mode: 0o600 }))
    .then(() => fs.promises.rename(tmp, file))
    .catch(() => undefined);
}

export async function flushLimitsCache(): Promise<void> {
  await pendingSave;
}

export async function limitsFast(): Promise<UsageLimitsReport | null> {
  await loadDiskCache();
  if (!cachedReport) return null;
  const stale = Date.now() - cachedReport.savedAt > FRESH_TTL_MS;
  return { ...cachedReport.report, refreshing: stale };
}

const PROVIDER_ORDER: readonly LimitProvider[] = [
  "claude",
  "codex",
  "antigravity",
  "grok",
  "cursor",
];

export async function limits(force = false): Promise<UsageLimitsReport> {
  await loadDiskCache();
  if (!force && cachedReport && Date.now() - cachedReport.savedAt <= FRESH_TTL_MS) {
    return { ...cachedReport.report, refreshing: false };
  }
  if (inFlight && !force) return inFlight;

  const task = (async (): Promise<UsageLimitsReport> => {
    const checkedAt = new Date().toISOString();
    const results = await Promise.all([
      probeClaude(checkedAt),
      probeCodex(checkedAt),
      probeAntigravity(checkedAt),
      probeGrok(checkedAt),
      probeCursor(checkedAt),
    ]);
    const providers = results
      .filter((item): item is ProviderLimits => item !== null)
      .sort((a, b) => PROVIDER_ORDER.indexOf(a.provider) - PROVIDER_ORDER.indexOf(b.provider));
    const report: UsageLimitsReport = {
      checkedAt,
      refreshing: false,
      providers,
    };
    const savedAt = Date.now();
    cachedReport = { savedAt, report };
    saveDiskCache(savedAt, report);
    return report;
  })();

  inFlight = task;
  try {
    return await task;
  } finally {
    if (inFlight === task) inFlight = null;
  }
}

export function warmLimitsCache(): void {
  void loadDiskCache().then(() => {
    if (!cachedReport || Date.now() - cachedReport.savedAt > FRESH_TTL_MS) {
      void limits(false).catch(() => undefined);
    }
  });
}
