export type Period = 0 | 1 | 7 | 30 | 90;
export type Provider = "claude" | "codex" | "grok";
export type Speed = "standard" | "fast" | "ultrafast";

export const PROVIDERS: readonly Provider[] = ["claude", "codex", "grok"];

export const PROVIDER_META = {
  claude: { label: "Claude Code", logo: "claude", color: "var(--magenta)" },
  codex: { label: "Codex", logo: "codex", color: "var(--cyan)" },
  grok: { label: "Grok", logo: "grok", color: "var(--blue)" },
} satisfies Record<Provider, { label: string; logo: string; color: string }>;

export function totals() {
  return {
    cost: 0,
    input: 0,
    read: 0,
    write: 0,
    output: 0,
    reasoning: 0,
    savings: 0,
    unpriced: 0,
    tokens: 0,
    records: 0,
    unpricedRecords: 0,
    inputCost: 0,
    readCost: 0,
    writeCost: 0,
    outputCost: 0,
    fastCost: 0,
    ultrafastCost: 0,
    speedPremium: 0,
  };
}

export type Totals = ReturnType<typeof totals>;

export function add(to: Totals, from: Totals) {
  to.cost += from.cost;
  to.input += from.input;
  to.read += from.read;
  to.write += from.write;
  to.output += from.output;
  to.reasoning += from.reasoning;
  to.savings += from.savings;
  to.unpriced += from.unpriced;
  to.tokens += from.tokens;
  to.records += from.records;
  to.unpricedRecords += from.unpricedRecords;
  to.inputCost += from.inputCost;
  to.readCost += from.readCost;
  to.writeCost += from.writeCost;
  to.outputCost += from.outputCost;
  to.fastCost += from.fastCost;
  to.ultrafastCost += from.ultrafastCost;
  to.speedPremium += from.speedPremium;
}

export type RequestRange = {
  days: Period;
  folder: boolean;
  force?: boolean;
};

export type BucketRow = {
  provider: Provider;
  model: string;
  values: Totals;
};

export type SpendingBucket = {
  start: number;
  day: string;
  hourStart?: string;
  rows: BucketRow[];
};

export type ProviderSessions = {
  provider: Provider;
  sessions: number;
};

export type Spending = {
  days: Period;
  folder: boolean;
  sinceDay: string;
  untilDay: string;
  sinceTime?: string;
  untilTime?: string;
  partial: boolean;
  refreshing: boolean;
  scanDurationMs: number;
  sessions: number;
  providerSessions: ProviderSessions[];
  buckets: SpendingBucket[];
};
