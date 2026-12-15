import { ChartNoAxesColumn, RefreshCw, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { add, type Period, type Spending, type Totals, totals } from "../../shared/spending";
import { formatTokens } from "../format";
import { useActions, useAppState } from "../store";
import "./usage.css";

const usd = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" });
const money = (n: number) => (n > 0 && n < 0.005 ? "<$0.01" : usd.format(n));
const tokens = (n: number) => (n >= 1e9 ? `${(n / 1e9).toFixed(2)}B` : formatTokens(n));
const cost = (v: Totals) => (v.unpriced && v.unpriced === v.tokens ? "—" : money(v.cost));
function sum(rows: { values: Totals }[]) {
  const total = totals();
  for (const row of rows) add(total, row.values);
  return total;
}
function label(start: number, hour: boolean) {
  return new Date(start).toLocaleString(
    undefined,
    hour ? { hour: "numeric", minute: "2-digit" } : { month: "short", day: "numeric" },
  );
}
function Breakdown({ report }: { report: Spending | null }) {
  const [metric, setMetric] = useState<"cost" | "tokens">("cost");
  const [time, setTime] = useState(false);
  if (!report) return <p role="status">Reading local usage…</p>;
  const hour = report.days === 1;
  const rows = report.buckets.flatMap((b) => b.rows);
  const total = sum(rows);
  const models = new Map<string, Totals>();
  for (const row of rows) {
    const name = row.model;
    const model = models.get(name) ?? totals();
    add(model, row.values);
    models.set(name, model);
  }
  const groups = report.buckets.map((b) => ({
    start: b.start,
    name: label(b.start, hour),
    values: sum(b.rows),
    claude: sum(b.rows.filter((r) => r.provider === "Claude")),
    codex: sum(b.rows.filter((r) => r.provider === "Codex")),
  }));
  const peak = Math.max(...groups.map((g) => g.values[metric])) || 1;
  const show = (v: Totals) => (metric === "tokens" ? tokens(v.tokens) : cost(v));
  const table = time
    ? groups.toReversed()
    : Array.from(models, ([name, values]) => ({ name, values })).sort(
        (a, b) => b.values[metric] - a.values[metric],
      );
  return (
    <>
      {report.partial && (
        <p role="alert">Some local logs could not be read. Totals may be incomplete.</p>
      )}
      {total.unpriced > 0 && (
        <p role="status">
          {tokens(total.unpriced)} tokens have no known rate and are excluded from cost estimates.
        </p>
      )}
      {!total.tokens ? (
        <p>No Claude or Codex usage found for this selection.</p>
      ) : (
        <>
          <div className="spend-summary">
            <div>
              <span className="dim">
                {metric === "cost" ? "Estimated API cost" : "Processed tokens"}
              </span>
              <strong>{show(total)}</strong>
              {(["Claude", "Codex"] as const).map((provider) => (
                <div key={provider} className="spend-row">
                  <span>
                    <i className={provider} />
                    {provider}
                  </span>
                  {show(sum(rows.filter((r) => r.provider === provider)))}
                </div>
              ))}
            </div>
            <div>
              <div className="spend-options">
                {(["cost", "tokens"] as const).map((m) => (
                  <button
                    key={m}
                    type="button"
                    aria-pressed={metric === m}
                    onClick={() => setMetric(m)}
                  >
                    {m === "cost" ? "Cost" : "Tokens"}
                  </button>
                ))}
              </div>
              <div className="spend-chart">
                {groups.map((g) => (
                  <div
                    key={g.start}
                    title={`${g.name} · ${show(g.values)}\nClaude ${show(g.claude)} · Codex ${show(g.codex)}`}
                  >
                    <i
                      className="Claude"
                      style={{ height: `${(100 * g.claude[metric]) / peak}%` }}
                    />
                    <i className="Codex" style={{ height: `${(100 * g.codex[metric]) / peak}%` }} />
                  </div>
                ))}
              </div>
              <div className="spend-row dim">
                <span>{groups[0]?.name}</span>
                <span>{groups.at(-1)?.name}</span>
              </div>
            </div>
          </div>
          <div className="spend-stats">
            {[
              ["Processed", tokens(total.tokens)],
              ["Cached input", tokens(total.read)],
              ["Uncached input", tokens(total.input + total.write)],
              ["Output", tokens(total.output)],
              ["Cache savings", money(total.savings)],
            ].map(([name, value]) => (
              <div key={name}>
                <span className="dim">{name}</span>
                <b>{value}</b>
              </div>
            ))}
          </div>
          <div className="spend-row">
            <b>Breakdown</b>
            <div className="spend-options">
              <button type="button" aria-pressed={!time} onClick={() => setTime(false)}>
                Model
              </button>
              <button type="button" aria-pressed={time} onClick={() => setTime(true)}>
                {hour ? "Hour" : "Day"}
              </button>
            </div>
          </div>
          <table>
            <thead>
              <tr>
                <th>{time ? (hour ? "Hour" : "Day") : "Model"}</th>
                <th>Cost</th>
                <th>Share</th>
                <th>Tokens</th>
              </tr>
            </thead>
            <tbody>
              {table.map(({ name, values }, index) => (
                <tr key={time ? groups.at(-1 - index)?.start : name}>
                  <td>{name}</td>
                  <td>
                    {cost(values)}
                    {values.unpriced > 0 && values.unpriced < values.tokens ? "*" : ""}
                  </td>
                  <td>
                    {total[metric]
                      ? `${((100 * values[metric]) / total[metric]).toFixed(1)}%`
                      : "—"}
                  </td>
                  <td title={values.tokens.toLocaleString()}>{tokens(values.tokens)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
      <p className="dim">
        Local Claude Code and Codex sessions, including other apps. Costs use reported amounts or
        estimated base API rates. Subscription charges may differ.
      </p>
    </>
  );
}

export function Usage() {
  const actions = useActions();
  const open = useAppState((s) => s.showUsage);
  const today = useAppState((s) => s.today);
  const report = useAppState((s) => s.report);
  const running = useAppState((s) => s.running);
  const dialog = useRef<HTMLDialogElement>(null);
  const [days, setDays] = useState<Period>(7);
  const [folder, setFolder] = useState(false);
  useEffect(() => {
    const refresh = () =>
      actions.loadSpending(open ? { days, folder } : { days: 0, folder: false });
    refresh();
    const timer = running ? setInterval(refresh, 15000) : setInterval(refresh, 60000);
    return () => clearInterval(timer);
  }, [actions, open, days, folder, running]);
  useEffect(() => {
    const el = dialog.current;
    if (!open || !el) return;
    el.showModal();
    return () => {
      el.close();
      document.querySelector<HTMLTextAreaElement>(".composer textarea")?.focus();
    };
  }, [open]);
  const total = sum(today?.buckets[0]?.rows ?? []);
  const incomplete = today?.partial || total.unpriced > 0;
  const hint =
    "Today's estimated API cost across local Claude and Codex sessions" +
    (incomplete ? " (partial)" : "") +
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
        {today ? cost(total) : "…"}
        {incomplete ? "*" : ""}
      </button>
      {open &&
        createPortal(
          <dialog
            ref={dialog}
            aria-label="Usage"
            className="spending"
            onKeyDown={(e) => {
              e.stopPropagation();
              if (e.key === "Escape") {
                e.preventDefault();
                actions.setUsageOpen(false);
              }
            }}
            onCancel={(e) => {
              e.preventDefault();
              actions.setUsageOpen(false);
            }}
          >
            <div className="spend-body">
              <div className="spend-row">
                <h2>Usage</h2>
                <div className="spend-options">
                  <button
                    type="button"
                    aria-label="Refresh usage"
                    onClick={() => actions.loadSpending({ days, folder })}
                  >
                    <RefreshCw size={15} />
                  </button>
                  <button
                    type="button"
                    aria-label="Close usage"
                    onClick={() => actions.setUsageOpen(false)}
                  >
                    Esc <X size={15} />
                  </button>
                </div>
              </div>
              <div className="spend-row">
                <div className="spend-options">
                  {([1, 7, 30, 90] as const).map((d) => (
                    <button
                      key={d}
                      type="button"
                      aria-pressed={days === d}
                      onClick={() => setDays(d)}
                    >
                      {d === 1 ? "Past 24h" : `${d} days`}
                    </button>
                  ))}
                </div>
                <div className="spend-options">
                  <button type="button" aria-pressed={!folder} onClick={() => setFolder(false)}>
                    All local
                  </button>
                  <button type="button" aria-pressed={folder} onClick={() => setFolder(true)}>
                    This folder
                  </button>
                </div>
              </div>
              <Breakdown
                report={report?.days === days && report.folder === folder ? report : null}
              />
            </div>
          </dialog>,
          document.body,
        )}
    </>
  );
}
