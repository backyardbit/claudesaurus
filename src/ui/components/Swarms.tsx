import {
  ArrowUpRight,
  Check,
  ChevronRight,
  CircleHelp,
  CornerDownRight,
  Hand,
  Minus,
  Workflow,
  X,
} from "lucide-react";
import { type CSSProperties, type ReactNode, useEffect, useState } from "react";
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

type Fraction = CSSProperties & Record<"--at", string>;
type Span = CSSProperties & Record<"--at" | "--span", string>;

const SHOWN_RUNS = 5;

const FLAGS = { asking: "Asking", blocked: "Needs you" } as const;

const SOURCE_LABELS = {
  workflow: "Workflow",
  agents: "Agents",
  subagents: "Subagents",
} satisfies Record<SwarmSource, string>;

const percent = (value: number) => `${(Math.min(1, Math.max(0, value)) * 100).toFixed(1)}%`;
const elapsed = (from: number, to: number) => formatCompactDuration(Math.max(0, to - from));
const settledCount = (members: SwarmMember[]) => members.filter(isSettledMember).length;
const failedCount = (members: SwarmMember[]) => members.filter((m) => m.status === "failed").length;
const waiting = (members: SwarmMember[]) =>
  members.find(
    (m): m is SwarmMember & { status: keyof typeof FLAGS } =>
      m.status === "blocked" || m.status === "asking",
  )?.status ?? null;

function phaseMembers(swarm: Swarm, index: number) {
  return swarm.members.filter((m) => m.phase === index);
}

function currentPhase(swarm: Swarm) {
  return (
    swarm.phases.find((p) => phaseMembers(swarm, p.index).some(isLiveMember)) ??
    swarm.phases.findLast((p) => phaseMembers(swarm, p.index).length > 0) ??
    null
  );
}

export function progressText(swarm: Swarm) {
  const phase = currentPhase(swarm);
  const scope = phase ? phaseMembers(swarm, phase.index) : swarm.members;
  if (scope.length === 0) return phase ? phase.title : "Starting";
  return `${phase ? `${phase.title} ` : ""}${settledCount(scope)}/${scope.length}`;
}

function Flag({ members }: { members: SwarmMember[] }) {
  const ask = waiting(members);
  if (ask) {
    return (
      <span className="swarm-flag" data-status={ask}>
        {FLAGS[ask]}
      </span>
    );
  }
  const failed = failedCount(members);
  if (failed === 0) return null;
  return (
    <span className="swarm-flag" data-status="failed">
      {failed} failed
    </span>
  );
}

export function PhaseTrack({ swarm }: { swarm: Swarm }) {
  const segments =
    swarm.phases.length > 0
      ? swarm.phases.map((p) => ({ key: p.index, members: phaseMembers(swarm, p.index) }))
      : [{ key: -1, members: swarm.members }];
  return (
    <span className="swarm-track" aria-hidden="true">
      {segments.map(({ key, members }) => {
        const done = settledCount(members);
        const state =
          members.length === 0 ? "pending" : done === members.length ? "done" : "working";
        const style: Fraction = {
          "--at": percent(members.length === 0 ? 0 : done / members.length),
          flexGrow: Math.max(1, members.length),
        };
        return <span key={key} data-state={state} style={style} />;
      })}
    </span>
  );
}

function StatusGlyph({ status }: { status: MemberStatus }) {
  switch (status) {
    case "done":
      return <Check size={12} strokeWidth={2.25} />;
    case "failed":
      return <X size={12} strokeWidth={2.25} />;
    case "asking":
      return <CircleHelp size={13} />;
    case "blocked":
      return <Hand size={13} />;
    case "stopped":
      return <Minus size={12} />;
    default:
      return <span className="swarm-glyph-dot" />;
  }
}

function IconButton({
  label,
  onClick,
  children,
}: {
  label: string;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <button
      type="button"
      className="swarm-icon-button"
      title={label}
      aria-label={label}
      onClick={(event) => {
        event.stopPropagation();
        onClick();
      }}
    >
      {children}
    </button>
  );
}

function MemberRow({
  member,
  logos,
  span,
  now,
  onJump,
}: {
  member: SwarmMember;
  logos: boolean;
  span: { start: number; length: number };
  now: number;
  onJump: (toolCallId: string) => void;
}) {
  const actions = useActions();
  const { subagentId, toolCallId } = member;
  const primary = subagentId
    ? () => actions.focusSubagent(subagentId)
    : toolCallId
      ? () => onJump(toolCallId)
      : null;
  const live = isLiveMember(member);
  const showSub = member.activity !== null && (live || member.status === "failed");
  const spark: Span | null =
    member.startedAt === null
      ? null
      : {
          "--at": percent((member.startedAt - span.start) / span.length),
          "--span": percent(((member.endedAt ?? now) - member.startedAt) / span.length),
        };
  const details = [
    member.agentName,
    member.toolCalls === null ? null : `${member.toolCalls} tool calls`,
    member.attempt > 1 ? `attempt ${member.attempt}` : null,
    member.branch,
  ].filter((part) => part !== null);
  const trail = [
    member.tokens === null ? null : formatTokens(member.tokens),
    member.startedAt === null ? "queued" : elapsed(member.startedAt, member.endedAt ?? now),
  ].filter((part) => part !== null);
  return (
    <div
      className="swarm-row"
      data-status={member.status}
      data-clickable={primary ? "" : undefined}
      title={details.join(" · ")}
    >
      {primary && (
        <button
          type="button"
          className="swarm-row-hit"
          aria-label={subagentId ? `Go to ${member.label}` : `Show ${member.label} in chat`}
          onClick={primary}
        />
      )}
      <span className="swarm-glyph">
        {logos ? (
          <span className="agent-mark-wrap">
            <AgentMark agentId={member.agentId} name={member.agentName} />
            {member.status !== "done" && <span className="status-dot" />}
          </span>
        ) : (
          <StatusGlyph status={member.status} />
        )}
      </span>
      <span className="swarm-row-name">{member.label}</span>
      <span className="swarm-row-end">
        {spark && (
          <span className="swarm-spark" aria-hidden="true">
            <span style={spark} />
          </span>
        )}
        <span className="swarm-trail">{trail.join(" · ")}</span>
        {(subagentId || toolCallId) && (
          <span className="swarm-row-actions">
            {toolCallId && (
              <IconButton label="Show in chat" onClick={() => onJump(toolCallId)}>
                <CornerDownRight size={13} />
              </IconButton>
            )}
            {subagentId && (
              <IconButton
                label={`Go to ${member.agentName}'s pane`}
                onClick={() => actions.focusSubagent(subagentId)}
              >
                <ArrowUpRight size={13} />
              </IconButton>
            )}
          </span>
        )}
      </span>
      {showSub && <span className="swarm-row-sub">{member.activity}</span>}
    </div>
  );
}

function Phase({
  swarm,
  index,
  title,
  rows,
}: {
  swarm: Swarm;
  index: number;
  title: string;
  rows: (members: SwarmMember[]) => ReactNode;
}) {
  const members = phaseMembers(swarm, index);
  const live = isLiveMember(swarm);
  const busy = members.some(isLiveMember);
  const [open, setOpen] = useState<boolean | null>(null);
  const shown = open ?? (busy || (!live && failedCount(members) > 0));
  const starts = members.flatMap((m) => (m.startedAt === null ? [] : [m.startedAt]));
  const ends = members.map((m) => m.endedAt ?? Number.POSITIVE_INFINITY);
  if (members.length === 0) {
    return (
      <div className="swarm-phase" data-empty="">
        <div className="swarm-phase-head">
          <span className="swarm-chevron" />
          <span className="swarm-phase-title">{title}</span>
        </div>
      </div>
    );
  }
  return (
    <div className="swarm-phase" data-open={shown ? "" : undefined}>
      <button
        type="button"
        className="swarm-phase-head"
        aria-expanded={shown}
        onClick={() => setOpen(!shown)}
      >
        <ChevronRight size={12} className="swarm-chevron" />
        <span className="swarm-phase-title">{title}</span>
        <span className="swarm-phase-count">
          {settledCount(members)}/{members.length}
        </span>
        <Flag members={members} />
        <span className="swarm-trail">
          {starts.length > 0 && !busy
            ? elapsed(Math.min(...starts), Math.max(...ends.filter(Number.isFinite)))
            : null}
        </span>
      </button>
      {shown && <div className="swarm-members">{rows(members)}</div>}
    </div>
  );
}

function Run({
  swarm,
  open,
  now,
  onToggle,
  onJump,
}: {
  swarm: Swarm;
  open: boolean;
  now: number;
  onToggle: () => void;
  onJump: (toolCallId: string) => void;
}) {
  const live = isLiveMember(swarm);
  const total = swarm.members.length;
  const kinds = new Set(swarm.members.map((m) => m.agentId ?? m.agentName));
  const logos = swarm.source === "subagents" || kinds.size > 1;
  const end = Math.max(
    swarm.endedAt ?? now,
    ...swarm.members.map((m) => m.endedAt ?? (m.startedAt === null ? 0 : now)),
  );
  const span = { start: swarm.startedAt, length: Math.max(1000, end - swarm.startedAt) };
  const meta = [
    SOURCE_LABELS[swarm.source],
    total > 0 ? `${settledCount(swarm.members)}/${total} agents` : null,
    swarm.tokens === null ? null : `${formatTokens(swarm.tokens)} tokens`,
  ].filter((part) => part !== null);
  const rows = (members: SwarmMember[]) =>
    members.map((m) => (
      <MemberRow key={m.key} member={m} logos={logos} span={span} now={now} onJump={onJump} />
    ));
  const unphased = swarm.members.filter(
    (m) => m.phase === null || !swarm.phases.some((p) => p.index === m.phase),
  );
  const { toolCallId } = swarm;
  return (
    <section className="swarm" data-open={open ? "" : undefined} data-live={live ? "" : undefined}>
      <div className="swarm-run-wrap">
        <button
          type="button"
          className="swarm-run"
          aria-expanded={open}
          title={swarm.description ?? undefined}
          onClick={onToggle}
        >
          <ChevronRight size={13} className="swarm-chevron" />
          <span className="swarm-run-title">{swarm.title}</span>
          <Flag members={swarm.members} />
          <span className="swarm-trail">{elapsed(swarm.startedAt, swarm.endedAt ?? now)}</span>
          <span className="swarm-run-meta">{meta.join(" · ")}</span>
        </button>
        {toolCallId && (
          <span className="swarm-row-actions swarm-run-actions">
            <IconButton label="Show in chat" onClick={() => onJump(toolCallId)}>
              <CornerDownRight size={13} />
            </IconButton>
          </span>
        )}
      </div>
      {live && <PhaseTrack swarm={swarm} />}
      {open && (
        <div className="swarm-body">
          {total === 0 && swarm.phases.length === 0 && (
            <div className="swarm-starting">Starting…</div>
          )}
          {unphased.length > 0 && <div className="swarm-members">{rows(unphased)}</div>}
          {swarm.phases.map((p) => (
            <Phase key={p.index} swarm={swarm} index={p.index} title={p.title} rows={rows} />
          ))}
        </div>
      )}
    </section>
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
  const [open, setOpen] = useState<string | null>(() => pickSwarm(swarms, selected)?.id ?? null);
  const [expanded, setExpanded] = useState(false);
  useEffect(() => {
    if (selected) setOpen(selected);
  }, [selected]);
  const listed = expanded ? swarms : swarms.slice(0, SHOWN_RUNS);
  return (
    <div className="side-panel-swarms">
      {listed.map((s) => (
        <Run
          key={s.id}
          swarm={s}
          open={s.id === open}
          now={now}
          onToggle={() => setOpen((current) => (current === s.id ? null : s.id))}
          onJump={onJump}
        />
      ))}
      {swarms.length > SHOWN_RUNS && (
        <button type="button" className="swarm-more" onClick={() => setExpanded((e) => !e)}>
          {expanded ? "Show fewer" : `${swarms.length - SHOWN_RUNS} earlier`}
        </button>
      )}
    </div>
  );
}

export function WorkflowCard({ tool }: { tool: ToolState }) {
  const run = useAppState((s) => s.workflows[tool.toolCallId]);
  const agent = useAppState((s) => s.agent);
  const actions = useActions();
  const swarm = workflowSwarm(tool, run, agent);
  const live = isLiveMember(swarm);
  const done = swarm.endedAt === null ? null : elapsed(swarm.startedAt, swarm.endedAt);
  return (
    <button
      type="button"
      className="subagent-card workflow-card"
      data-status={swarm.status}
      title="Show this workflow in the side panel"
      onClick={() => actions.selectSwarm(swarm.id)}
    >
      <Workflow size={14} className="workflow-card-glyph" />
      <span className="subagent-title">{swarm.title}</span>
      <span className="subagent-details">
        <span className="subagent-agent dim">Workflow</span>
        <span className="workflow-card-fill" />
        {live && <PhaseTrack swarm={swarm} />}
        <Flag members={swarm.members} />
      </span>
      <span className="workflow-card-state">
        {live ? progressText(swarm) : `${swarm.status === "failed" ? "Failed" : "Done"} · ${done}`}
      </span>
      <ArrowUpRight size={13} className="subagent-open" />
    </button>
  );
}
