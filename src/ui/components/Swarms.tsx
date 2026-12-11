import {
  ArrowUpRight,
  Bot,
  ChevronDown,
  CircleHelp,
  CornerDownRight,
  GitBranch,
  Hand,
  Network,
  Workflow,
} from "lucide-react";
import { type CSSProperties, useState } from "react";
import { formatCompactDuration, formatTokens } from "../format";
import { type ToolState, useActions, useAppState } from "../store";
import {
  isLiveMember,
  isSettledMember,
  type MemberStatus,
  type Swarm,
  type SwarmMember,
  type SwarmSource,
  workflowSwarm,
} from "../swarms";
import { AgentMark } from "./Subagents";

type Percent = CSSProperties & Record<"--at" | "--span", string>;
type TrackStyle = CSSProperties & Record<"--at", string>;

const SHOWN_RUNS = 4;
const STEPS_S = [1, 2, 5, 10, 15, 30, 60, 120, 300, 600, 900, 1800, 3600, 7200, 14400];

const STATUS_LABELS = {
  queued: "Queued",
  working: "Working",
  asking: "Asking",
  blocked: "Needs you",
  done: "Done",
  failed: "Failed",
  stopped: "Stopped",
} satisfies Record<MemberStatus, string>;

const SOURCE_LABELS = {
  workflow: "Workflow",
  agents: "Agents",
  subagents: "Subagents",
} satisfies Record<SwarmSource, string>;

function SourceIcon({ source }: { source: SwarmSource }) {
  if (source === "workflow") return <Workflow size={14} />;
  if (source === "agents") return <Bot size={14} />;
  return <Network size={14} />;
}

function tickLabel(ms: number) {
  const s = Math.round(ms / 1000);
  if (s === 0) return "0";
  if (s < 60) return `${s}s`;
  if (s < 3600) {
    const rest = s % 60;
    return rest === 0
      ? `${Math.floor(s / 60)}m`
      : `${Math.floor(s / 60)}:${String(rest).padStart(2, "0")}`;
  }
  const minutes = Math.floor((s % 3600) / 60);
  return minutes === 0 ? `${Math.floor(s / 3600)}h` : `${Math.floor(s / 3600)}h${minutes}`;
}

export function axisTicks(span: number) {
  const step = (STEPS_S.find((s) => span / (s * 1000) <= 4) ?? STEPS_S.at(-1) ?? 1) * 1000;
  return Array.from({ length: Math.floor(span / step) + 1 }, (_, i) => i * step);
}

function settledCount(members: SwarmMember[]) {
  return members.filter(isSettledMember).length;
}

function runTime(swarm: Swarm, now: number) {
  return formatCompactDuration(Math.max(0, (swarm.endedAt ?? now) - swarm.startedAt));
}

function progressText(swarm: Swarm) {
  const total = swarm.members.length;
  if (total === 0) return swarm.phases[0] ? `${swarm.phases[0].title} · starting` : "Starting";
  const live = swarm.phases.findLast((p) => swarm.members.some((m) => m.phase === p.index));
  const scope = live ? swarm.members.filter((m) => m.phase === live.index) : swarm.members;
  const prefix = live && isLiveMember(swarm) ? `${live.title} · ` : "";
  return `${prefix}${settledCount(scope)}/${scope.length} done`;
}

function MarkStack({ members }: { members: SwarmMember[] }) {
  const seen = new Map<string, SwarmMember>();
  for (const m of members) seen.set(m.agentId ?? m.agentName, m);
  const kinds = [...seen.values()].slice(0, 4);
  return (
    <span className="swarm-marks">
      {kinds.map((m) => (
        <AgentMark key={m.agentId ?? m.agentName} agentId={m.agentId} name={m.agentName} />
      ))}
    </span>
  );
}

function RunCard({
  swarm,
  now,
  selected,
  onSelect,
}: {
  swarm: Swarm;
  now: number;
  selected: boolean;
  onSelect: (id: string) => void;
}) {
  const total = swarm.members.length;
  const fraction = total === 0 ? 0 : settledCount(swarm.members) / total;
  const live = isLiveMember(swarm);
  const style: TrackStyle = { "--at": `${Math.round(fraction * 100)}%` };
  return (
    <button
      type="button"
      className="swarm-run"
      data-status={swarm.status}
      data-selected={selected ? "" : undefined}
      onClick={() => onSelect(swarm.id)}
    >
      <span className="swarm-run-head">
        <span className="status-dot" />
        <span className="swarm-run-title">{swarm.title}</span>
        <span className="panel-row-time">
          {live ? runTime(swarm, now) : `${STATUS_LABELS[swarm.status]} · ${runTime(swarm, now)}`}
        </span>
      </span>
      <span className="swarm-run-meta">
        <MarkStack members={swarm.members} />
        <span className="swarm-run-source">{SOURCE_LABELS[swarm.source]}</span>
        <span className="swarm-run-progress-text">{progressText(swarm)}</span>
      </span>
      <span className="swarm-run-bar" style={style} />
    </button>
  );
}

function PhaseStrip({ swarm }: { swarm: Swarm }) {
  if (swarm.phases.length < 2) return null;
  return (
    <div className="swarm-phases">
      {swarm.phases.map((phase) => {
        const members = swarm.members.filter((m) => m.phase === phase.index);
        const done = settledCount(members);
        const failed = members.filter((m) => m.status === "failed").length;
        const state =
          members.length === 0 ? "waiting" : done === members.length ? "done" : "working";
        const style: TrackStyle = {
          "--at": `${members.length === 0 ? 0 : Math.round((done / members.length) * 100)}%`,
          flexGrow: Math.max(2, members.length),
        };
        return (
          <div key={phase.index} className="swarm-phase" data-state={state} style={style}>
            <span className="swarm-phase-bar" />
            <span className="swarm-phase-label">
              <span className="swarm-phase-title">{phase.title}</span>
              {members.length > 0 && (
                <span className="swarm-phase-count">
                  {done}/{members.length}
                </span>
              )}
              {failed > 0 && <span className="swarm-phase-failed">{failed} failed</span>}
            </span>
          </div>
        );
      })}
    </div>
  );
}

function Attention({ members }: { members: SwarmMember[] }) {
  const actions = useActions();
  const waiting = members.filter((m) => m.status === "asking" || m.status === "blocked");
  if (waiting.length === 0) return null;
  return (
    <div className="swarm-attention">
      {waiting.map((m) => (
        <button
          key={m.key}
          type="button"
          className="panel-card-urgent"
          data-status={m.status}
          disabled={m.subagentId === null}
          onClick={() => m.subagentId && actions.focusSubagent(m.subagentId)}
        >
          <div className="panel-row-head">
            {m.status === "blocked" ? <Hand size={13} /> : <CircleHelp size={13} />}
            <span className="panel-item-title">{m.label}</span>
            <span className="panel-urgent-label">{STATUS_LABELS[m.status]}</span>
            <ArrowUpRight size={12} className="panel-item-action" />
          </div>
          {m.activity && <div className="panel-urgent-detail">{m.activity}</div>}
        </button>
      ))}
    </div>
  );
}

type Group = { key: string; title: string | null; members: SwarmMember[] };

function groups(swarm: Swarm): Group[] {
  const unphased = swarm.members.filter(
    (m) => m.phase === null || !swarm.phases.some((p) => p.index === m.phase),
  );
  const phased = swarm.phases.map((p) => ({
    key: `phase-${p.index}`,
    title: p.title,
    members: swarm.members.filter((m) => m.phase === p.index),
  }));
  return unphased.length > 0 || phased.length === 0
    ? [{ key: "unphased", title: null, members: unphased }, ...phased]
    : phased;
}

function Timeline({
  swarm,
  now,
  shown,
  onHover,
  onPick,
}: {
  swarm: Swarm;
  now: number;
  shown: string | null;
  onHover: (key: string | null) => void;
  onPick: (member: SwarmMember) => void;
}) {
  const live = isLiveMember(swarm);
  const start = swarm.startedAt;
  const lastEnd = Math.max(
    swarm.endedAt ?? now,
    ...swarm.members.map((m) => m.endedAt ?? (m.startedAt === null ? 0 : now)),
  );
  const span = Math.max(10_000, lastEnd - start);
  const at = (t: number) => `${(((t - start) / span) * 100).toFixed(2)}%`;
  const ticks = axisTicks(span);
  const nowStyle: TrackStyle = { "--at": at(Math.min(now, start + span)) };
  return (
    <div className="swarm-timeline">
      <div className="swarm-axis" aria-hidden="true">
        <span />
        <span className="swarm-axis-track">
          {ticks.map((t) => {
            const style: TrackStyle = { "--at": at(start + t) };
            return (
              <span key={t} className="swarm-tick" style={style}>
                {tickLabel(t)}
              </span>
            );
          })}
        </span>
      </div>
      <div className="swarm-rows">
        <div className="swarm-grid" aria-hidden="true">
          {ticks.map((t) => {
            const style: TrackStyle = { "--at": at(start + t) };
            return <span key={t} className="swarm-gridline" style={style} />;
          })}
          {live && <span className="swarm-now" style={nowStyle} />}
        </div>
        {groups(swarm).map((group) => (
          <div key={group.key} className="swarm-group">
            {group.title !== null && (
              <div className="swarm-group-title">
                <span>{group.title}</span>
                {group.members.length > 0 && (
                  <span className="swarm-group-count">
                    {settledCount(group.members)}/{group.members.length}
                  </span>
                )}
              </div>
            )}
            {group.members.length === 0 && (
              <div className="swarm-row-empty">{live ? "Not started" : "Skipped"}</div>
            )}
            {group.members.map((m) => {
              const end = m.endedAt ?? now;
              const bar: Percent | null =
                m.startedAt === null
                  ? null
                  : {
                      "--at": at(m.startedAt),
                      "--span": `${Math.max(0.8, ((end - m.startedAt) / span) * 100).toFixed(2)}%`,
                    };
              return (
                <button
                  key={m.key}
                  type="button"
                  className="swarm-row"
                  data-status={m.status}
                  data-shown={shown === m.key ? "" : undefined}
                  onMouseEnter={() => onHover(m.key)}
                  onMouseLeave={() => onHover(null)}
                  onFocus={() => onHover(m.key)}
                  onBlur={() => onHover(null)}
                  onClick={() => onPick(m)}
                >
                  <span className="swarm-row-label">
                    <span className="agent-mark-wrap">
                      <AgentMark agentId={m.agentId} name={m.agentName} />
                      <span className="status-dot" />
                    </span>
                    <span className="swarm-row-name">{m.label}</span>
                  </span>
                  <span className="swarm-row-track">
                    {bar ? (
                      <span className="swarm-bar" style={bar} />
                    ) : (
                      <span className="swarm-queued" style={nowStyle}>
                        queued
                      </span>
                    )}
                  </span>
                </button>
              );
            })}
          </div>
        ))}
      </div>
    </div>
  );
}

function Inspector({
  member,
  now,
  onJump,
}: {
  member: SwarmMember;
  now: number;
  onJump: (toolCallId: string) => void;
}) {
  const actions = useActions();
  const facts = [
    member.agentName,
    member.startedAt === null
      ? null
      : formatCompactDuration(Math.max(0, (member.endedAt ?? now) - member.startedAt)),
    member.tokens === null ? null : `${formatTokens(member.tokens)} tokens`,
    member.toolCalls === null
      ? null
      : `${member.toolCalls} tool ${member.toolCalls === 1 ? "call" : "calls"}`,
    member.attempt > 1 ? `attempt ${member.attempt}` : null,
  ].filter((f) => f !== null);
  return (
    <div className="swarm-inspector" data-status={member.status}>
      <div className="swarm-inspector-head">
        <AgentMark agentId={member.agentId} name={member.agentName} />
        <span className="swarm-inspector-title">{member.label}</span>
        <span className="swarm-inspector-status">
          <span className="status-dot" />
          {STATUS_LABELS[member.status]}
        </span>
      </div>
      <div className="swarm-inspector-facts">{facts.join(" · ")}</div>
      {member.activity && <div className="swarm-inspector-activity mono">{member.activity}</div>}
      {(member.subagentId || member.toolCallId || member.branch) && (
        <div className="swarm-inspector-actions">
          {member.branch && (
            <span className="panel-branch mono" title={`Works on branch ${member.branch}`}>
              <GitBranch size={10} />
              <span>{member.branch.replace(/^claudesaurus\//, "")}</span>
            </span>
          )}
          <span className="swarm-spacer" />
          {member.toolCallId && (
            <button
              type="button"
              className="swarm-action"
              onClick={() => member.toolCallId && onJump(member.toolCallId)}
            >
              Show in chat <CornerDownRight size={12} />
            </button>
          )}
          {member.subagentId && (
            <button
              type="button"
              className="swarm-action"
              onClick={() => member.subagentId && actions.focusSubagent(member.subagentId)}
            >
              Open pane <ArrowUpRight size={12} />
            </button>
          )}
        </div>
      )}
    </div>
  );
}

function defaultMember(members: SwarmMember[]) {
  return (
    members.find((m) => m.status === "asking" || m.status === "blocked") ??
    members.findLast((m) => m.status === "working") ??
    members.find((m) => m.status === "failed") ??
    members.at(-1) ??
    null
  );
}

function RunDetail({
  swarm,
  now,
  onJump,
}: {
  swarm: Swarm;
  now: number;
  onJump: (toolCallId: string) => void;
}) {
  const [hovered, setHovered] = useState<string | null>(null);
  const [pinned, setPinned] = useState<string | null>(null);
  const shownKey = hovered ?? pinned;
  const member =
    swarm.members.find((m) => m.key === shownKey) ??
    swarm.members.find((m) => m.key === pinned) ??
    defaultMember(swarm.members);
  const total = swarm.members.length;
  const live = isLiveMember(swarm);
  return (
    <section className="swarm-detail" data-status={swarm.status}>
      <header className="swarm-head">
        <div className="swarm-head-top">
          <span className="swarm-source" title={SOURCE_LABELS[swarm.source]}>
            <SourceIcon source={swarm.source} />
          </span>
          <h3 className="swarm-title">{swarm.title}</h3>
          <span className="swarm-state">
            <span className="status-dot" />
            {live && swarm.status === "working" ? "Running" : STATUS_LABELS[swarm.status]}
          </span>
        </div>
        {swarm.description && <p className="swarm-desc">{swarm.description}</p>}
        <dl className="swarm-stats">
          <div>
            <dt>Agents</dt>
            <dd>
              {settledCount(swarm.members)}
              <span className="swarm-stat-of">/{total}</span>
            </dd>
          </div>
          {swarm.tokens !== null && (
            <div>
              <dt>Tokens</dt>
              <dd>{formatTokens(swarm.tokens)}</dd>
            </div>
          )}
          <div>
            <dt>{live ? "Running" : "Took"}</dt>
            <dd>{runTime(swarm, now)}</dd>
          </div>
          {swarm.toolCallId && (
            <button
              type="button"
              className="swarm-action swarm-head-jump"
              onClick={() => swarm.toolCallId && onJump(swarm.toolCallId)}
            >
              Show in chat <CornerDownRight size={12} />
            </button>
          )}
        </dl>
        <PhaseStrip swarm={swarm} />
      </header>
      <Attention members={swarm.members} />
      {total === 0 ? (
        <div className="swarm-empty">
          {live ? "Waiting for the first agent to start…" : "No agents ran."}
        </div>
      ) : (
        <Timeline
          swarm={swarm}
          now={now}
          shown={member?.key ?? null}
          onHover={setHovered}
          onPick={(m) => setPinned((current) => (current === m.key ? null : m.key))}
        />
      )}
      {member && <Inspector member={member} now={now} onJump={onJump} />}
    </section>
  );
}

export function WorkflowCard({ tool }: { tool: ToolState }) {
  const run = useAppState((s) => s.workflows[tool.toolCallId]);
  const agent = useAppState((s) => s.agent);
  const actions = useActions();
  const swarm = workflowSwarm(tool, run, agent);
  const live = isLiveMember(swarm);
  return (
    <button
      type="button"
      className="subagent-card"
      data-status={swarm.status}
      title="Show this workflow in the Swarms panel"
      onClick={() => actions.selectSwarm(swarm.id)}
    >
      <span className="agent-mark">
        <Workflow size={13} />
      </span>
      <span className="subagent-title">{swarm.title}</span>
      <span className="subagent-agent dim">Workflow</span>
      <span className="subagent-activity mono">{progressText(swarm)}</span>
      <span className="subagent-status">
        <span className="status-dot" />
        {live && swarm.status === "working" ? "Running" : STATUS_LABELS[swarm.status]}
      </span>
      <span className="subagent-open">
        Open <ArrowUpRight size={12} />
      </span>
    </button>
  );
}

export function pickSwarm(swarms: Swarm[], selected: string | null) {
  return (
    swarms.find((s) => s.id === selected) ??
    swarms.find((s) => isLiveMember(s)) ??
    swarms[0] ??
    null
  );
}

export function SwarmsView({
  swarms,
  selected,
  now,
  onJump,
}: {
  swarms: Swarm[];
  selected: string | null;
  now: number;
  onJump: (toolCallId: string) => void;
}) {
  const actions = useActions();
  const [expanded, setExpanded] = useState(false);
  const current = pickSwarm(swarms, selected);
  if (!current) return null;
  const listed = expanded ? swarms : swarms.slice(0, SHOWN_RUNS);
  return (
    <div className="side-panel-swarms">
      {swarms.length > 1 && (
        <section className="panel-section">
          <div className="panel-section-title">
            <span>Runs</span>
            <span className="panel-section-count">{swarms.length}</span>
          </div>
          <div className="swarm-runs">
            {listed.map((s) => (
              <RunCard
                key={s.id}
                swarm={s}
                now={now}
                selected={s.id === current.id}
                onSelect={actions.selectSwarm}
              />
            ))}
            {swarms.length > SHOWN_RUNS && (
              <button
                type="button"
                className="swarm-more"
                data-expanded={expanded ? "" : undefined}
                onClick={() => setExpanded((e) => !e)}
              >
                {expanded ? "Show fewer" : `${swarms.length - SHOWN_RUNS} earlier`}
                <ChevronDown size={12} />
              </button>
            )}
          </div>
        </section>
      )}
      <RunDetail key={current.id} swarm={current} now={now} onJump={onJump} />
    </div>
  );
}
