import { Download, RefreshCw, X } from "lucide-react";
import { memo, useState } from "react";
import type { Connector } from "../../shared/protocol";
import { useActions, useAppState } from "../store";
import { AgentMark } from "./Subagents";

function ConnectorRow({ connector }: { connector: Connector }) {
  const actions = useActions();
  const active = useAppState((s) => s.agent?.id === connector.id);
  const starting = useAppState((s) => s.switching || s.replaying || s.phase === "connecting");
  const busy = useAppState((s) => s.running);
  const nextChat = useAppState(
    (s) => s.session && !s.session.features.resume && s.items.length > 0,
  );
  const { id, name, version, cli, status, changes, problem } = connector;
  const reconnect = status === "reconnect";
  const action = reconnect ? "Reconnect" : status === "failed" ? "Retry" : "Update";
  const detail = changes.length
    ? changes.join(" · ")
    : [version, cli && `CLI ${cli}`].filter(Boolean).join(" · ");
  return (
    <div className="connector-row">
      <AgentMark agentId={id} name={name} />
      <div className="connector-info">
        <strong>{name}</strong> <span className="dim">{detail}</span>
        {problem && <div className="connector-error">{problem}</div>}
      </div>
      {status === "installing" ? (
        <span>Updating…</span>
      ) : reconnect && active && nextChat ? (
        <span>Next chat</span>
      ) : (
        status !== "current" && (
          <button
            type="button"
            className="chip update-toast-action"
            disabled={active && (starting || (busy && reconnect))}
            title={active && busy ? "Reconnect after this turn" : `${action} ${name}`}
            onClick={() => actions.updateConnector(id)}
          >
            {reconnect ? <RefreshCw size={12} /> : <Download size={12} />}
            {action}
          </button>
        )
      )}
    </div>
  );
}

export const ConnectorUpdates = memo(function ConnectorUpdates({
  menu,
  hidden,
}: {
  menu: boolean;
  hidden?: boolean;
}) {
  const actions = useActions();
  const { connectors, checking, problem } = useAppState((s) => s.connectors);
  const [dismissed, setDismissed] = useState("");
  const pending = connectors.filter((item) => item.status !== "current");
  const key = pending.map((item) => [item.id, ...item.changes, item.status].join("/")).join(",");
  if (hidden || (!menu && (!pending.length || key === dismissed))) return null;
  return (
    <section
      className={menu ? "connector-list" : "connector-banner"}
      aria-label="Connector updates"
    >
      {menu && (
        <div className="connector-header">
          <strong>Connectors</strong>
          <button
            type="button"
            className="chip"
            disabled={checking}
            onClick={actions.checkConnectors}
          >
            <RefreshCw size={12} />
            {checking ? "Checking…" : "Check for updates"}
          </button>
        </div>
      )}
      {menu && problem && <div className="connector-error">{problem}</div>}
      <div className="connector-rows" aria-live="polite">
        {(menu ? connectors : pending).map((connector) => (
          <ConnectorRow key={connector.id} connector={connector} />
        ))}
      </div>
      {!menu && (
        <button
          type="button"
          className="icon-button"
          aria-label="Dismiss connector updates"
          title="Dismiss · review in /agent"
          onClick={() => setDismissed(key)}
        >
          <X size={14} />
        </button>
      )}
    </section>
  );
});
