export type Period = 0 | 1 | 7 | 30 | 90;
export type Provider = "Claude" | "Codex";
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
}
export type RequestRange = { days: Period; folder: boolean };
export type Spending = RequestRange & {
  partial: boolean;
  buckets: { start: number; rows: { provider: Provider; model: string; values: Totals }[] }[];
};
