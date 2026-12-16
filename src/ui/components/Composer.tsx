import type { AvailableCommand } from "@agentclientprotocol/sdk";
import { ArrowUp, CornerDownLeft, Play, Square, Terminal, X } from "lucide-react";
import {
  type ClipboardEvent,
  type KeyboardEvent,
  memo,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { PROJECTS_AGENT_ID, type ProjectChoice } from "../../shared/projectIcons";
import type { AgentChoice, PastSession, PromptImage, SessionInfo } from "../../shared/protocol";
import { modelKey } from "../../shared/protocol";
import { formatAge, shortPath } from "../format";
import { trackRexCaret } from "../rexCaret";
import { useActions, useAppState } from "../store";
import {
  type Choice,
  ConfigChips,
  ContextChip,
  choices,
  modelOptions,
  SelectChip,
} from "./ConfigChips";
import { ConnectorUpdates } from "./ConnectorUpdates";
import { filterModels, ModelPicker, useModels } from "./ModelPicker";
import { ProjectLogo } from "./ProjectLogo";
import { AgentMark } from "./Subagents";
import { Usage } from "./Usage";

const MAX_ITEMS = 11;
const AGENT_COLUMNS = 3;
const CONSUMED_KEY_WINDOW_MS = 100;
const EDIT_BACKUP_MS = 250;
const EMPTY_COMMANDS: AvailableCommand[] = [];
const EMPTY_ENTRIES: MenuEntry[] = [];
const TYPED_INPUT = new Set(["insertText", "insertLineBreak", "insertParagraph"]);
const RESUME_PATTERN = /^\/resume\s+(.*)$/s;
const FORK_PATTERN = /^\/fork\s+(.*)$/s;
const EFFORT_PATTERN = /^\/effort\s+(.*)$/s;
const MODEL_PATTERN = /^\/model\s+(.*)$/s;
const PROJECT_PATTERN = /^\/project\s+(.*)$/s;
const SESSION_ID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

const LOCAL_COMMANDS: AvailableCommand[] = [
  { name: "new", description: "Start a new chat" },
  { name: "clear", description: "Start a new chat, as /new does" },
  { name: "resume", description: "Open a past chat from this folder" },
  { name: "restart", description: "Restart Claudesaurus and resume this chat" },
  { name: "fork", description: "Continue this chat with another agent, in a new pane" },
  { name: "usage", description: "View local token usage and estimated costs" },
  { name: "model", description: "Choose the model" },
  { name: "effort", description: "Choose the reasoning effort" },
  { name: "project", description: "Open one of your Claude Code Projects" },
  { name: "patches", description: "Draw only changed areas" },
  { name: "tiles", description: "Draw in PixelGUI tiles" },
  { name: "quit", description: "Close Claudesaurus" },
];
const LOCAL_NAMES = new Set(LOCAL_COMMANDS.map((c) => c.name));

type MenuEntry = {
  key: string;
  logo?: ProjectChoice;
  name: string;
  detail: string;
  mono: boolean;
  typed: boolean;
  current?: boolean;
  pick(): void;
  fill(): void;
};

function matchesWords(haystack: string, query: string) {
  const lower = haystack.toLowerCase();
  return query
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)
    .every((w) => lower.includes(w));
}

export function matchCommands(
  commands: AvailableCommand[],
  text: string,
  canResume: boolean,
  updateVersion: string | null = null,
  canPickModel = false,
  canOpenProjects = false,
  canPickEffort = false,
) {
  const match = /^\/(\S*)$/.exec(text);
  if (!match) return [];
  const query = (match[1] ?? "").toLowerCase();
  const local = LOCAL_COMMANDS.filter(
    (c) =>
      (canResume || c.name !== "resume") &&
      (canPickEffort || c.name !== "effort") &&
      (canPickModel || c.name !== "model") &&
      (canOpenProjects || c.name !== "project"),
  ).map((c) =>
    c.name === "restart" && updateVersion
      ? { ...c, description: `Apply update v${updateVersion} and resume this chat` }
      : c,
  );
  const ordered = updateVersion
    ? [...local.filter((c) => c.name === "restart"), ...local.filter((c) => c.name !== "restart")]
    : local;
  const all = [
    ...ordered,
    ...commands.filter(
      (c) =>
        (c.name !== "agent" && !LOCAL_NAMES.has(c.name)) || (c.name === "effort" && !canPickEffort),
    ),
  ];
  return [
    ...all.filter((c) => c.name.toLowerCase().startsWith(query)),
    ...all.filter(
      (c) => !c.name.toLowerCase().startsWith(query) && c.name.toLowerCase().includes(query),
    ),
  ].slice(0, MAX_ITEMS);
}

export function matchSessions(sessions: PastSession[], query: string, currentId: string | null) {
  return sessions
    .filter(
      (p) => p.sessionId !== currentId && matchesWords(`${p.title ?? ""} ${p.sessionId}`, query),
    )
    .slice(0, MAX_ITEMS);
}

function matchNamed<T extends { name: string; description: string | null }>(
  items: T[],
  query: string,
  id: (item: T) => string,
) {
  const named = items.filter((i) => matchesWords(`${i.name} ${id(i)}`, query));
  const described = items.filter(
    (i) => !named.includes(i) && matchesWords(`${i.name} ${id(i)} ${i.description ?? ""}`, query),
  );
  return [...named, ...described];
}

export function matchAgents(agents: AgentChoice[], query: string) {
  return matchNamed(agents, query, (a) => a.id);
}

export function matchConfigChoices(items: Choice[], query: string) {
  const term = query.trim().toLowerCase();
  const exact = (c: Choice) => c.value.toLowerCase() === term || c.name.toLowerCase() === term;
  return matchNamed(items, query, (c) => c.value).sort(
    (a, b) => Number(exact(b)) - Number(exact(a)),
  );
}

export function moveInGrid(selected: number, key: string, count: number, columns: number) {
  if (key === "ArrowLeft" || key === "ArrowRight") {
    return (selected + (key === "ArrowRight" ? 1 : -1) + count) % count;
  }
  const step = key === "ArrowUp" ? -columns : key === "ArrowDown" ? columns : 0;
  const next = selected + step;
  return next < 0 || next >= count ? selected : next;
}

function readImage(file: File) {
  return new Promise<PromptImage>((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(reader.error);
    reader.onload = () => {
      const url = String(reader.result);
      resolve({ mimeType: file.type, data: url.slice(url.indexOf(",") + 1) });
    };
    reader.readAsDataURL(file);
  });
}

const ComposerStatus = memo(function ComposerStatus({
  configOptions,
  session,
}: {
  configOptions: Parameters<typeof ConfigChips>[0]["options"];
  session: SessionInfo | null;
}) {
  return (
    <div className="composer-status">
      <ModelPicker />
      {modelOptions(configOptions)
        .slice(1)
        .map((option) => (
          <SelectChip key={option.id} option={option} />
        ))}
      <ConfigChips options={configOptions} />
      <span className="status-cwd mono" title={session?.cwd}>
        {session && shortPath(session.cwd)}
      </span>
      <Usage />
      <ContextChip />
    </div>
  );
});

export const Composer = memo(function Composer({
  toggleTranscript,
}: {
  toggleTranscript: () => void;
}) {
  const actions = useActions();
  const phase = useAppState((s) => s.phase);
  const running = useAppState((s) => s.running);
  const session = useAppState((s) => s.session);
  const configOptions = useAppState((s) => s.configOptions);
  const commands = useAppState((s) => s.commands);
  const queue = useAppState((s) => s.queue);
  const pastSessions = useAppState((s) => s.pastSessions);
  const pendingPermission = useAppState((s) => s.permissions[0] ?? null);
  const updateVersion = useAppState((s) => s.updateVersion);
  const agent = useAppState((s) => s.agent);
  const agents = useAppState((s) => s.agents);
  const projects = useAppState((s) => s.projects);
  const projectsProblem = useAppState((s) => s.projectsProblem);

  const auth = useAppState((s) => (s.phase === "auth" ? s.auth : null));
  const draft = useAppState((s) => s.draft);
  const suggestion = useAppState((s) => (s.running ? null : s.suggestion));
  const canResume = session?.features.resume ?? false;
  const pending = useAppState((s) => s.pendingModel);
  const changingProvider = pending && pending.agent.id !== agent?.id;
  const canOpenProjects = !changingProvider && agent?.id === PROJECTS_AGENT_ID;
  const routing = useAppState((s) => s.routing);
  const { models, selected: chosen, starred, pick, locked } = useModels();
  const ready =
    !routing &&
    (phase === "ready" || (pending !== null && (phase === "auth" || phase === "failed")));
  const agentName = pending?.agent.name ?? agent?.name ?? "the agent";
  const effort = configOptions.find((o) => o.category === "thought_level" && choices(o).length > 0);
  const canPickEffort = !changingProvider && effort !== undefined;
  const canPickModel = !routing && (!locked || models.length > 0);

  const bashRunning = useAppState((s) => s.bashRunning);
  const [bash, setBash] = useState(false);
  const [hasText, setHasText] = useState(false);
  const [slashText, setSlashText] = useState("");
  const [images, setImages] = useState<PromptImage[]>([]);
  const textRef = useRef("");
  const hasTextRef = useRef(false);
  const slashTextRef = useRef("");
  const imagesRef = useRef<PromptImage[]>(images);
  imagesRef.current = images;
  const savedImages = useRef<PromptImage[]>(images);
  const editTimer = useRef<number | null>(null);
  const input = useRef<HTMLTextAreaElement>(null);

  const flushEdit = useCallback(() => {
    if (editTimer.current !== null) {
      window.clearTimeout(editTimer.current);
      editTimer.current = null;
    }
    const currentImages = imagesRef.current;
    const imagesChanged = savedImages.current !== currentImages;
    savedImages.current = currentImages;
    window.claudesaurus?.send({
      type: "edit",
      text: textRef.current,
      images: imagesChanged ? currentImages : undefined,
    });
  }, []);

  const scheduleEdit = useCallback(
    (immediate: boolean) => {
      if (immediate) {
        flushEdit();
        return;
      }
      if (editTimer.current === null) {
        editTimer.current = window.setTimeout(flushEdit, EDIT_BACKUP_MS);
      }
    },
    [flushEdit],
  );

  const syncText = useCallback(
    (next: string, updateDom: boolean) => {
      textRef.current = next;
      const shell = next.startsWith("!");
      const displayed = shell ? next.slice(1) : next;
      if (updateDom) {
        const el = input.current;
        if (el && el.value !== displayed) {
          el.value = displayed;
          el.dispatchEvent(new Event("input", { bubbles: false }));
        }
      }
      setBash(shell);
      const nonEmpty = displayed.trim() !== "";
      if (nonEmpty !== hasTextRef.current) {
        hasTextRef.current = nonEmpty;
        setHasText(nonEmpty);
      }
      const nextSlash = next.startsWith("/") ? next : "";
      if (nextSlash !== slashTextRef.current) {
        slashTextRef.current = nextSlash;
        setSlashText(nextSlash);
      }
      scheduleEdit(next === "");
    },
    [scheduleEdit],
  );

  useEffect(() => {
    if (savedImages.current !== images) flushEdit();
  }, [images, flushEdit]);

  useEffect(() => {
    const flushOnHide = () => {
      if (editTimer.current !== null) flushEdit();
    };
    window.addEventListener("pagehide", flushOnHide);
    document.addEventListener("visibilitychange", flushOnHide);
    return () => {
      if (editTimer.current !== null) {
        window.clearTimeout(editTimer.current);
        editTimer.current = null;
      }
      window.removeEventListener("pagehide", flushOnHide);
      document.removeEventListener("visibilitychange", flushOnHide);
    };
  }, [flushEdit]);
  const [selected, setSelected] = useState(0);
  const [menuDismissed, setMenuDismissed] = useState(false);
  const caret = window.claudesaurus?.caret;
  useLayoutEffect(() => {
    if (input.current && caret) return trackRexCaret(input.current, caret);
  }, [caret]);
  const consumedKeyAt = useRef(Number.NEGATIVE_INFINITY);

  useEffect(() => {
    if (draft === null) return;
    const taken = actions.takeDraft();
    if (taken === null) return;
    const typed = textRef.current;
    syncText(typed.trim() === "" ? taken : `${typed.trimEnd()}\n\n${taken}`, true);
    input.current?.focus();
  }, [draft, actions, syncText]);

  const slash = slashText !== "";
  const resumeQuery = slash && canResume ? (RESUME_PATTERN.exec(slashText)?.[1] ?? null) : null;
  const resuming = resumeQuery !== null;
  const agentQuery = slash ? (FORK_PATTERN.exec(slashText)?.[1] ?? null) : null;

  const choosingAgent = agentQuery !== null;

  const modelQuery = slash && canPickModel ? (MODEL_PATTERN.exec(slashText)?.[1] ?? null) : null;
  const effortQuery = slash && canPickEffort ? (EFFORT_PATTERN.exec(slashText)?.[1] ?? null) : null;
  const configQuery = effortQuery;
  const config = effort;
  const choosingModel = modelQuery !== null;
  useEffect(() => {
    if (choosingModel) actions.listModels();
  }, [choosingModel, actions]);
  const choosingConfig = choosingModel || configQuery !== null;
  const projectQuery =
    slash && canOpenProjects ? (PROJECT_PATTERN.exec(slashText)?.[1] ?? null) : null;
  const choosingProject = projectQuery !== null;
  const picking = resuming || choosingAgent || choosingConfig || choosingProject;

  const matches = useMemo(
    () =>
      !slash || menuDismissed || picking
        ? EMPTY_COMMANDS
        : matchCommands(
            commands,
            slashText,
            canResume,
            updateVersion,
            canPickModel,
            canOpenProjects,
            canPickEffort,
          ),
    [
      slash,
      commands,
      slashText,
      menuDismissed,
      picking,
      canResume,
      updateVersion,
      canPickModel,
      canPickEffort,
      canOpenProjects,
    ],
  );
  const projectMatches = useMemo(
    () =>
      projectQuery === null || menuDismissed
        ? []
        : (projects ?? []).filter((p) => matchesWords(p.name, projectQuery)).slice(0, MAX_ITEMS),
    [projects, projectQuery, menuDismissed],
  );
  const agentMatches = useMemo(
    () => (agentQuery === null || menuDismissed ? [] : matchAgents(agents ?? [], agentQuery)),
    [agents, agentQuery, menuDismissed],
  );
  const configMatches = useMemo(
    () =>
      configQuery === null || menuDismissed || !config
        ? []
        : matchConfigChoices(choices(config), configQuery),
    [config, configQuery, menuDismissed],
  );
  const sessionMatches = useMemo(
    () =>
      resumeQuery === null || menuDismissed
        ? []
        : matchSessions(pastSessions ?? [], resumeQuery, session?.sessionId ?? null),
    [pastSessions, resumeQuery, menuDismissed, session],
  );

  const entries: MenuEntry[] = choosingProject
    ? projectMatches.map((p) => ({
        key: p.id,
        logo: p,
        name: p.name,
        detail:
          p.waitingCount > 0
            ? `${p.waitingCount} waiting on you`
            : p.lastActivityAt
              ? formatAge(p.lastActivityAt, Date.now())
              : "",
        mono: false,
        typed: true,
        pick: () => pickWith(() => actions.openProject(p.id)),
        fill: () => pickWith(() => actions.openProject(p.id)),
      }))
    : choosingAgent
      ? agentMatches.map((c) => ({
          key: c.id,
          name: c.name,
          detail: "",
          mono: false,
          typed: true,
          pick: () => pickWith(() => actions.fork(c.id)),
          fill: () => pickWith(() => actions.fork(c.id)),
        }))
      : modelQuery !== null && !menuDismissed
        ? filterModels(models, modelQuery, starred).map((m) => ({
            key: modelKey(m),
            name: m.name,
            detail: (starred(m) ? "★ " : "") + m.agent.name,
            mono: false,
            typed: true,
            current: chosen && modelKey(chosen) === modelKey(m),
            pick: () => pickWith(() => pick(m)),
            fill: () => pickWith(() => pick(m)),
          }))
        : choosingConfig && config
          ? configMatches.map((c) => ({
              key: c.value,
              name: c.name,
              detail: c.description ?? "",
              mono: false,
              typed: true,
              current: c.value === config.currentValue,
              pick: () => pickWith(() => actions.setConfig(config.id, c.value)),
              fill: () => pickWith(() => actions.setConfig(config.id, c.value)),
            }))
          : resuming
            ? sessionMatches.map((p) => ({
                key: p.sessionId,
                name: p.title ?? "Untitled chat",
                detail: p.updatedAt ? formatAge(p.updatedAt, Date.now()) : "",
                mono: false,
                typed: true,
                pick: () => pickWith(() => actions.resume(p.sessionId)),
                fill: () => pickWith(() => actions.resume(p.sessionId)),
              }))
            : matches.length === 0
              ? EMPTY_ENTRIES
              : matches.map((c) => ({
                  key: c.name,
                  name: `/${c.name}`,
                  detail: c.description ?? "",
                  mono: true,
                  typed: `/${c.name}`.toLowerCase().startsWith(slashText.toLowerCase()),
                  pick: () => (c.input ? complete(c) : submit(false, `/${c.name}`)),
                  fill: () => complete(c),
                }));

  const active = entries[Math.min(selected, entries.length - 1)];
  const menuTitle = menuDismissed
    ? null
    : resuming
      ? pastSessions === null
        ? "Listing chats…"
        : entries.length > 0
          ? "Resume a chat"
          : resumeQuery.trim()
            ? "No chats match"
            : "No other chats in this folder"
      : choosingAgent
        ? agents === null
          ? "Listing agents…"
          : entries.length > 0
            ? "Fork to an agent in a new pane"
            : "No agents match"
        : choosingConfig
          ? entries.length > 0
            ? effortQuery !== null
              ? "Choose reasoning effort"
              : "Choose a model"
            : effortQuery !== null
              ? "No effort levels match"
              : "No models match"
          : choosingProject
            ? projects === null
              ? "Listing your projects…"
              : projectsProblem !== null
                ? projectsProblem
                : entries.length > 0
                  ? "Open a project"
                  : projectQuery.trim()
                    ? "No projects match"
                    : "You have no Claude Code Projects yet"
            : null;
  const menuOpen = entries.length > 0 || menuTitle !== null;
  const canSend =
    ready && !bashRunning && (bash ? hasText && !images.length : hasText || images.length > 0);

  useEffect(() => {
    const el = input.current;
    if (!el) return;
    const dropConsumed = (e: InputEvent) => {
      if (
        TYPED_INPUT.has(e.inputType) &&
        performance.now() - consumedKeyAt.current < CONSUMED_KEY_WINDOW_MS
      ) {
        e.preventDefault();
      }
    };
    el.addEventListener("beforeinput", dropConsumed);
    return () => {
      el.removeEventListener("beforeinput", dropConsumed);
    };
  }, []);

  useEffect(() => {
    if (resuming) actions.listSessions();
  }, [resuming, actions]);

  useEffect(() => {
    if (choosingProject) actions.listProjects();
  }, [choosingProject, actions]);

  useEffect(() => {
    if (choosingAgent) actions.listAgents();
  }, [choosingAgent, actions]);

  useEffect(() => {
    const onWindowKey = (e: globalThis.KeyboardEvent) => {
      if (e.defaultPrevented) return;
      if (e.target instanceof HTMLTextAreaElement) return;
      if (e.target instanceof HTMLInputElement && e.target.type !== "range") return;
      if (e.key === "Escape" && !e.ctrlKey && !e.metaKey && !e.altKey) {
        e.preventDefault();
        if (menuOpen) setMenuDismissed(true);
        else if (bash) syncText("", true);
        else if (bashRunning) actions.cancelBash();
        else actions.cancel();
        return;
      }
      if (e.ctrlKey && !e.metaKey && !e.altKey && e.key.toLowerCase() === "c") {
        e.preventDefault();
        const selection = window.getSelection()?.toString() ?? "";
        if (selection) actions.copy(selection);
        else actions.cancel();
        return;
      }
      if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) input.current?.focus();
    };
    window.addEventListener("keydown", onWindowKey);
    return () => window.removeEventListener("keydown", onWindowKey);
  }, [actions, menuOpen, bash, bashRunning, syncText]);

  function pickWith(fn: () => void) {
    fn();
    syncText("", true);
    setSelected(0);
  }

  function complete(command: AvailableCommand) {
    syncText(`/${command.name} `, true);
    setSelected(0);
  }

  function openMenu(prefix: string) {
    syncText(prefix, true);
    setMenuDismissed(false);
  }

  function submit(now = false, value = textRef.current) {
    if (bashRunning) return;
    if (value.startsWith("!")) {
      if (!canSend || !bash || value.includes("\0")) return;
      actions.runBash(value.slice(1).trimStart());
      syncText("", true);
      return;
    }
    const command = value.trim();
    if (command === "/fork") return openMenu(`${command} `);
    if (choosingAgent) return;
    if (command === "/usage") return pickWith(() => actions.setUsageOpen(true));
    if (command === "/restart") return pickWith(actions.restart);
    if (command === "/quit" || command === "/exit") return actions.quit();
    if (command === "/model" && canPickModel) return openMenu("/model ");
    if (!ready || (command === "" && images.length === 0)) return;
    if (command === "/resume" && canResume) return openMenu("/resume ");
    if (command === "/effort" && canPickEffort) return openMenu("/effort ");
    if (command === "/project" && canOpenProjects) return openMenu("/project ");
    if (choosingConfig || choosingProject) return;
    if (resuming) {
      const id = resumeQuery.trim();
      if (SESSION_ID_PATTERN.test(id)) pickWith(() => actions.resume(id));
      return;
    }
    if (command === "/new" || command === "/clear") actions.newSession();
    else if (command === "/patches") actions.setDrawing("patches");
    else if (command === "/tiles") actions.setDrawing("tiles");
    else {
      actions.send({ text: command, images }, { now });
    }
    syncText("", true);
    setImages([]);
  }

  function handleKey(e: KeyboardEvent<HTMLTextAreaElement>) {
    const currentText = textRef.current;
    if (e.key === "Backspace" && currentText === "!") {
      e.preventDefault();
      return syncText("", true);
    }
    if (e.key === "Escape" && (bash || bashRunning)) {
      e.preventDefault();
      if (bash) syncText("", true);
      else actions.cancelBash();
      return;
    }
    if (currentText === "" && /^[1-9]$/.test(e.key)) {
      const idx = Number(e.key) - 1;
      const method = auth?.methods[idx];
      if (method) {
        e.preventDefault();
        return actions.authenticate(method.id);
      }
      const option = pendingPermission?.options[idx];
      if (option && pendingPermission) {
        e.preventDefault();
        return actions.answerPermission(pendingPermission.requestId, option.optionId);
      }
    }
    if (suggestion && currentText === "" && e.key === "Tab" && !e.shiftKey) {
      e.preventDefault();
      return syncText(suggestion.startsWith("!") ? ` ${suggestion}` : suggestion, true);
    }
    if (menuOpen) {
      if (choosingAgent && e.key.startsWith("Arrow") && entries.length > 0) {
        e.preventDefault();
        return setSelected(moveInGrid(selected, e.key, entries.length, AGENT_COLUMNS));
      }
      if ((e.key === "ArrowDown" || e.key === "ArrowUp") && entries.length > 0) {
        e.preventDefault();
        return setSelected(
          (selected + (e.key === "ArrowDown" ? 1 : -1) + entries.length) % entries.length,
        );
      }
      if (e.key === "Tab" && active) {
        e.preventDefault();
        return active.fill();
      }
      if (e.key === "Enter" && !e.shiftKey && active && (active.typed || selected > 0)) {
        e.preventDefault();
        return active.pick();
      }
      if (e.key === "Escape") {
        e.preventDefault();
        return setMenuDismissed(true);
      }
    }
    if (e.key === "Tab" && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault();
      return toggleTranscript();
    }
    if (e.key === "Enter" && !e.nativeEvent.isComposing) {
      if (e.ctrlKey) {
        e.preventDefault();
        if (canSend) submit(true);
        else if (!bash && !bashRunning && queue.length > 0) actions.sendQueuedNow(0);
        return;
      }
      if (!e.shiftKey) {
        e.preventDefault();
        return submit();
      }
    }
    if (e.key === "Escape") {
      e.preventDefault();
      return actions.cancel();
    }
    if (e.ctrlKey && e.key === "c") {
      const el = e.currentTarget;
      const picked =
        el.value.slice(el.selectionStart, el.selectionEnd) ||
        (window.getSelection()?.toString() ?? "");
      e.preventDefault();
      if (picked) actions.copy(picked);
      else if (bashRunning) actions.cancelBash();
      else if (running && !bash) actions.cancel();
      else syncText("", true);
      return;
    }
    if (e.ctrlKey && e.key === "d" && currentText === "") {
      e.preventDefault();
      actions.quit();
    }
  }

  async function onPaste(e: ClipboardEvent<HTMLTextAreaElement>) {
    const files = [...e.clipboardData.files].filter((f) => f.type.startsWith("image/"));
    if (files.length === 0) return;
    e.preventDefault();
    const pasted = await Promise.all(files.map(readImage));
    setImages((current) => [...current, ...pasted]);
  }

  return (
    <div className="composer-wrap">
      <ConnectorUpdates menu={false} hidden={menuOpen} />
      {queue.length > 0 && (
        <div className="queue">
          {queue.map((item, index) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: queued drafts have no identity but their position
            <div key={index} className="queued">
              <span
                className="dim"
                title={
                  item.unconfirmed
                    ? "Check the conversation before resending. The connection dropped before delivery was confirmed."
                    : undefined
                }
              >
                {item.unconfirmed ? "Check delivery" : item.recovered ? "Restored" : "Queued"}
              </span>
              <span className="queued-text">{item.text || "Image"}</span>
              <button
                type="button"
                className="icon-button"
                title="Send now (ctrl+enter)"
                onClick={() => actions.sendQueuedNow(index)}
              >
                <CornerDownLeft size={13} />
              </button>
              <button
                type="button"
                className="icon-button"
                title="Remove"
                onClick={() => actions.unqueue(index)}
              >
                <X size={13} />
              </button>
            </div>
          ))}
        </div>
      )}
      {menuOpen && (
        <div
          className={`command-menu ${resuming || choosingAgent || choosingProject ? "sessions" : ""}`}
        >
          {menuTitle !== null && <div className="menu-title">{menuTitle}</div>}
          {choosingAgent ? (
            <>
              <div
                className="agent-tiles"
                style={{ gridTemplateColumns: `repeat(${AGENT_COLUMNS}, minmax(0, 1fr))` }}
              >
                {agentMatches.map((choice, index) => (
                  <button
                    type="button"
                    key={choice.id}
                    className={`agent-tile ${entries[index] === active ? "selected" : ""}`}
                    onClick={() => {
                      pickWith(() => actions.fork(choice.id));
                      input.current?.focus();
                    }}
                  >
                    <AgentMark agentId={choice.id} name={choice.name} />
                    <span className="agent-tile-name">
                      {choice.name}
                      {choice.id === agent?.id && (
                        <span className="agent-tile-current">Current</span>
                      )}
                    </span>
                  </button>
                ))}
              </div>
              <ConnectorUpdates menu />
            </>
          ) : (
            entries.map((entry) => (
              <button
                type="button"
                key={entry.key}
                className={`menu-item ${entry === active ? "selected" : ""}`}
                ref={entry === active ? (el) => el?.scrollIntoView({ block: "nearest" }) : null}
                onClick={() => {
                  entry.pick();
                  input.current?.focus();
                }}
              >
                <span className={`menu-name ${entry.mono ? "mono" : ""}`}>
                  {entry.logo && (
                    <ProjectLogo icon={entry.logo.icon} color={entry.logo.color} size={22} />
                  )}
                  {entry.logo?.hasUnread && <span className="project-unread" title="Unread" />}
                  {entry.name}
                  {entry.current && <span className="agent-tile-current"> Current</span>}
                </span>
                <span className="menu-description">{entry.detail}</span>
              </button>
            ))
          )}
        </div>
      )}
      {bash && (
        <div className="bash-hint">
          <strong>Enter runs locally</strong>
          <span>
            {images.length
              ? "Remove attachments to run Bash"
              : "Command and output go into context"}
          </span>
          <button
            type="button"
            onClick={() => {
              syncText("", true);
              input.current?.focus();
            }}
          >
            <kbd>Esc</kbd> Cancel
          </button>
        </div>
      )}
      <div className={bash ? "composer bash-mode" : "composer"}>
        {images.length > 0 && (
          <div className="attachments">
            {images.map((image, index) => (
              // biome-ignore lint/suspicious/noArrayIndexKey: attachments have no identity but their position
              <div key={index} className="attachment">
                <img src={`data:${image.mimeType};base64,${image.data}`} alt="Attachment" />
                <button
                  type="button"
                  className="icon-button"
                  onClick={() => setImages(images.filter((_, i) => i !== index))}
                >
                  <X size={12} />
                </button>
              </div>
            ))}
          </div>
        )}
        <div className="composer-input">
          {bash && (
            <span className="bash-label">
              <Terminal size={16} /> Bash
            </span>
          )}
          <textarea
            ref={input}
            // biome-ignore lint/a11y/noAutofocus: the composer is the page's one input
            autoFocus
            rows={1}
            defaultValue=""
            placeholder={
              bash
                ? "Enter a command"
                : phase === "connecting"
                  ? `Starting ${agentName}…`
                  : phase === "auth" && !pending
                    ? `Sign in to ${agentName} above, or choose a model`
                    : suggestion
                      ? `${suggestion}   (Tab to use)`
                      : `Ask ${agentName} anything`
            }
            onChange={(e) => {
              const value = bash ? `!${e.target.value}` : e.target.value;
              const wasSlash = slashTextRef.current !== "";
              syncText(value, !bash && value.startsWith("!"));
              if (wasSlash || value.startsWith("/")) {
                setSelected(0);
                setMenuDismissed(false);
              }
            }}
            onKeyDown={(e) => {
              handleKey(e);
              if (e.isDefaultPrevented()) consumedKeyAt.current = performance.now();
            }}
            onPaste={onPaste}
          />
          {bashRunning ? (
            <button
              type="button"
              className="send stop"
              title="Stop Bash"
              onClick={actions.cancelBash}
            >
              <Square size={13} fill="currentColor" />
            </button>
          ) : bash ? (
            <button
              type="button"
              className="send bash-run"
              disabled={!canSend}
              onClick={() => submit()}
            >
              <Play size={12} fill="currentColor" />
              Run
            </button>
          ) : running && !canSend ? (
            <button type="button" className="send stop" title="Stop (esc)" onClick={actions.cancel}>
              <Square size={13} fill="currentColor" />
            </button>
          ) : (
            <button
              type="button"
              className="send"
              title={running ? "Queue message (ctrl+enter sends now)" : "Send"}
              disabled={!canSend}
              onClick={() => submit()}
            >
              <ArrowUp size={16} />
            </button>
          )}
        </div>
      </div>
      <ComposerStatus configOptions={changingProvider ? [] : configOptions} session={session} />
    </div>
  );
});
