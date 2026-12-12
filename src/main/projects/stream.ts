import { z } from "zod";
import type { ProjectEvent } from "../../shared/projects";
import { API, projectPath, signInHeaders } from "./api";
import { flag, MessageSchema, text } from "./messages";
import type { ClaudeSignIn } from "./signIn";

const QUIET_LIMIT = 35_000;
const SETTLED_AFTER = 35_000;
const FIRST_DELAY = 2_000;
const LONGEST_DELAY = 30_000;
const LONGEST_RETRY_AFTER = 300_000;
const REFUSALS = new Set([401, 403, 404, 410]);
const REFUSALS_ALLOWED = 3;
const THREAD_EVENTS = new Set([
  "channel_message_updated",
  "channel_message_reactions",
  "channel_message_deleted",
  "thread_deleted",
  "thread_resolved",
  "thread_session_bound",
]);

export type StreamFrame = { id: string | null; event: string; data: string };

export function readFrames(pending: string, chunk: string) {
  const joined = pending + chunk;
  const held = joined.endsWith("\r") ? "\r" : "";
  const blocks = joined
    .slice(0, joined.length - held.length)
    .replace(/\r\n?/g, "\n")
    .split("\n\n");
  const rest = blocks.pop() ?? "";
  const frames = blocks.flatMap((block): StreamFrame[] => {
    let id: string | null = null;
    let event: string | null = null;
    const data: string[] = [];
    for (const line of block.split("\n")) {
      const colon = line.indexOf(":");
      if (colon === 0 || line === "") continue;
      const field = colon === -1 ? line : line.slice(0, colon);
      const value = colon === -1 ? "" : line.slice(colon + 1).replace(/^ /, "");
      if (field === "id") id = value;
      if (field === "event") event = value;
      if (field === "data") data.push(value);
    }
    if (id === null && event === null && data.length === 0) return [];
    return [{ id, event: event ?? "message", data: data.join("\n") }];
  });
  return { frames, pending: rest + held };
}

const ThreadEventSchema = z.object({ thread_root_id: text });
const ClosingSchema = z.object({ last_event_id: z.string().min(1) });
const ActivitySchema = z.object({
  session_id: z.string().min(1),
  thread_root_id: text,
  working: flag,
});

function parsed(data: string) {
  try {
    return JSON.parse(data);
  } catch {
    return null;
  }
}

export function eventOf(projectId: string, frame: StreamFrame): ProjectEvent | null {
  const name = frame.event.replace(/^private_/, "");
  const data = parsed(frame.data);
  if (name === "channel_message") {
    const message = MessageSchema.safeParse(data);
    return message.success
      ? { projectId, type: "message", message: message.data }
      : { projectId, type: "changed", threadId: null };
  }
  if (THREAD_EVENTS.has(name)) {
    const named = ThreadEventSchema.safeParse(data);
    return {
      projectId,
      type: "changed",
      threadId: named.success ? named.data.thread_root_id : null,
    };
  }
  if (name === "session_activity") {
    const activity = ActivitySchema.safeParse(data);
    if (!activity.success) return null;
    return {
      projectId,
      type: "activity",
      sessionId: activity.data.session_id,
      threadId: activity.data.thread_root_id,
      working: activity.data.working,
    };
  }
  return null;
}

export function redialDelay(attempt: number, random: number) {
  const whole = Math.min(FIRST_DELAY * 2 ** attempt, LONGEST_DELAY);
  return whole / 2 + (whole / 2) * random;
}

export type StreamClock<Timer> = {
  now(): number;
  random(): number;
  after(milliseconds: number, run: () => void): Timer;
  cancel(timer: Timer): void;
};

const systemClock: StreamClock<NodeJS.Timeout> = {
  now: () => Date.now(),
  random: () => Math.random(),
  after: (milliseconds, run) => setTimeout(run, milliseconds),
  cancel: (timer) => clearTimeout(timer),
};

export function watchProject(options: {
  projectId: string;
  signIn: () => Promise<ClaudeSignIn>;
  onEvent: (event: ProjectEvent) => void;
  fetch?: typeof fetch;
}) {
  return watchProjectOn(systemClock, options);
}

export function watchProjectOn<Timer>(
  clock: StreamClock<Timer>,
  options: Parameters<typeof watchProject>[0],
) {
  const { projectId, onEvent } = options;
  const send = options.fetch ?? fetch;
  const path = `${API}${projectPath(projectId)}/messages/stream`;
  let stopped = false;
  let lastEventId: string | null = null;
  let attempt = 0;
  let refusals = 0;
  let dialling: AbortController | null = null;
  let opened: number | null = null;
  let waiting: Timer | null = null;
  let quiet: Timer | null = null;

  const expectNews = () => {
    if (quiet !== null) clock.cancel(quiet);
    quiet = clock.after(QUIET_LIMIT, () => dialling?.abort());
  };

  async function listen(signal: AbortSignal) {
    const signIn = await options.signIn();
    const query = new URLSearchParams({ caught_up: "true" });
    if (lastEventId === null) query.set("from", "tail");
    else query.set("from_id", lastEventId);
    const response = await send(`${path}?${query}`, {
      headers: { ...signInHeaders(signIn), Accept: "text/event-stream" },
      signal,
    });
    if (!response.ok || response.body === null) {
      refusals = REFUSALS.has(response.status) ? refusals + 1 : 0;
      if (response.status === 400) lastEventId = null;
      await response.body?.cancel().catch(() => undefined);
      const asked = Number(response.headers.get("retry-after")) * 1000;
      return Number.isFinite(asked) ? Math.min(asked, LONGEST_RETRY_AFTER) : 0;
    }
    refusals = 0;
    opened = clock.now();
    onEvent({ projectId, type: "live", live: true });
    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let pending = "";
    while (true) {
      const { done, value } = await reader.read();
      if (done) return 0;
      expectNews();
      const read = readFrames(pending, decoder.decode(value, { stream: true }));
      pending = read.pending;
      for (const frame of read.frames) {
        if (frame.id) lastEventId = frame.id;
        if (frame.event === "stream_closing") {
          const closing = ClosingSchema.safeParse(parsed(frame.data));
          if (closing.success) lastEventId = closing.data.last_event_id;
        }
        const event = eventOf(projectId, frame);
        if (event !== null && !stopped) onEvent(event);
      }
    }
  }

  async function dial() {
    waiting = null;
    if (stopped) return;
    const controller = new AbortController();
    dialling = controller;
    opened = null;
    expectNews();
    const asked = await listen(controller.signal).catch(() => 0);
    if (quiet !== null) clock.cancel(quiet);
    quiet = null;
    if (stopped) return;
    if (opened !== null) {
      onEvent({ projectId, type: "live", live: false });
      if (clock.now() - opened >= SETTLED_AFTER) attempt = 0;
    }
    if (refusals >= REFUSALS_ALLOWED) return;
    const delay = Math.max(redialDelay(attempt, clock.random()), asked);
    attempt += 1;
    waiting = clock.after(delay, () => void dial());
  }

  void dial();

  return {
    stop() {
      stopped = true;
      dialling?.abort();
      if (quiet !== null) clock.cancel(quiet);
      if (waiting !== null) clock.cancel(waiting);
      quiet = null;
      waiting = null;
    },
  };
}
