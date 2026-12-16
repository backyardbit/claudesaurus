import { Check, Star } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { type ModelChoice, modelKey } from "../../shared/protocol";
import { useActions, useAppState } from "../store";
import { choices, modelOptions } from "./ConfigChips";
import { Popover } from "./Popover";
import { AgentMark } from "./Subagents";

export function useModels() {
  const actions = useActions();
  const agent = useAppState((s) => s.agent);
  const config = useAppState((s) => s.configOptions);
  const catalog = useAppState((s) => s.catalog);
  const favorites = useAppState((s) => s.favorites);
  const pending = useAppState((s) => s.pendingModel);
  const locked = useAppState(
    (s) =>
      s.running ||
      s.session?.loadingHistory ||
      s.items.some((i) => i.kind === "user" || i.kind === "assistant"),
  );
  const available = useAppState((s) => !s.signedOut && s.phase === "ready");
  const option = available ? modelOptions(config)[0] : undefined;
  const local = agent && option ? choices(option).map((c) => ({ ...c, agent })) : [];
  const current = local.find((m) => m.value === option?.currentValue);
  const selected = pending ?? current;
  const models = locked ? local : [...local, ...catalog.filter((m) => m.agent.id !== agent?.id)];
  const starred = (m: ModelChoice) => favorites.includes(modelKey(m));
  function pick(m: ModelChoice) {
    if (locked && option) actions.setConfig(option.id, m.value);
    else actions.pickModel(current && modelKey(current) === modelKey(m) ? null : m);
  }
  return { models, selected, starred, pick, locked };
}

export function filterModels(
  models: ModelChoice[],
  query: string,
  starred: (m: ModelChoice) => boolean,
) {
  const term = query.trim().toLowerCase();
  const words = term.split(/\s+/);
  function score(m: ModelChoice) {
    const label = [m.name, m.value, m.agent.name, m.agent.id].join(" ").toLowerCase();
    if (term && (m.name.toLowerCase() === term || m.value.toLowerCase() === term)) return 0;
    if (words.every((w) => label.includes(w))) return starred(m) ? 1 : 2;
    return words.every((w) => `${label} ${(m.description ?? "").toLowerCase()}`.includes(w))
      ? 3
      : 4;
  }
  return models.filter((m) => score(m) < 4).sort((a, b) => score(a) - score(b));
}

function ModelMenu({ close }: { close: () => void }) {
  const { models, selected, starred, pick, locked } = useModels();
  const actions = useActions();
  const loading = useAppState((s) => s.loadingModels);
  const [tab, setTab] = useState(models.some(starred) ? "favorites" : "all");
  const [query, setQuery] = useState("");
  const [index, setIndex] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    input.current?.focus();
  }, []);
  const agents = new Map(models.map((m) => [m.agent.id, m.agent.name]));
  const visible = filterModels(
    models.filter(
      (m) =>
        query.trim() || tab === "all" || (tab === "favorites" ? starred(m) : m.agent.id === tab),
    ),
    query,
    starred,
  );
  const active = visible[Math.min(index, visible.length - 1)];
  function choose(m: ModelChoice) {
    pick(m);
    close();
    document.querySelector<HTMLTextAreaElement>(".composer-wrap textarea")?.focus();
  }
  return (
    <div className="model-menu">
      <input
        ref={input}
        placeholder="Search models and providers"
        aria-label="Search models and providers"
        value={query}
        onChange={(e) => {
          setQuery(e.target.value);
          setIndex(0);
        }}
        onKeyDown={(e) => {
          if (e.key === "Enter" && active) {
            e.preventDefault();
            choose(active);
          }
          if (e.key === "ArrowDown" || e.key === "ArrowUp") {
            e.preventDefault();
            setIndex(
              Math.max(0, Math.min(visible.length - 1, index + (e.key === "ArrowDown" ? 1 : -1))),
            );
          }
        }}
      />
      <div className="model-tabs">
        {[["all", "All"], ["favorites", "★ Favorites"], ...agents].map(([id, name]) => (
          <button
            type="button"
            key={id}
            className="chip"
            aria-pressed={!query.trim() && tab === id}
            onClick={() => {
              setTab(id ?? "all");
              setQuery("");
              setIndex(0);
              input.current?.focus();
            }}
          >
            {name}
          </button>
        ))}
      </div>
      <div className="model-results">
        {visible.map((m) => {
          const key = modelKey(m);
          const marked = starred(m);
          return (
            <div key={key} className="model-row">
              <button
                type="button"
                className={active === m ? "menu-item selected" : "menu-item"}
                ref={active === m ? (el) => el?.scrollIntoView({ block: "nearest" }) : null}
                onClick={() => choose(m)}
                title={m.description ?? m.value}
              >
                <AgentMark agentId={m.agent.id} name={m.agent.name} />
                <span>
                  {m.name}
                  <span className="menu-description">{m.agent.name}</span>
                </span>
                {selected && modelKey(selected) === key && <Check size={15} />}
              </button>
              <button
                type="button"
                className="icon-button"
                aria-pressed={marked}
                aria-label={`${marked ? "Unfavorite" : "Favorite"} ${m.agent.name} ${m.name}`}
                onClick={() => actions.favorite(key, !marked)}
              >
                <Star size={15} fill={marked ? "currentColor" : "none"} />
              </button>
            </div>
          );
        })}
        {loading && !locked ? (
          <div className="menu-title">Checking signed-in providers…</div>
        ) : (
          !visible.length && (
            <div className="menu-title">
              {tab === "favorites" && !query
                ? "Star a model in All to save it here."
                : "No matching models"}
            </div>
          )
        )}
      </div>
      {locked && <div className="menu-title">Use /fork to continue with another provider.</div>}
    </div>
  );
}

export function ModelPicker() {
  const actions = useActions();
  const agent = useAppState((s) => s.agent);
  const busy = useAppState((s) => s.routing || s.switching || s.phase === "connecting");
  const { selected } = useModels();
  const provider = selected?.agent ?? agent;
  return (
    <Popover
      onOpen={actions.listModels}
      trigger={(toggle) => (
        <button
          type="button"
          className="status-button strong"
          title="Choose a model (/model)"
          disabled={busy}
          onClick={toggle}
        >
          {provider && <AgentMark agentId={provider.id} name={provider.name} />}
          {selected?.name ?? "Choose model"}
        </button>
      )}
      render={(close) => <ModelMenu close={close} />}
    />
  );
}
