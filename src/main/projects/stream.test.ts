import { describe, expect, it } from "vitest";
import type { ProjectEvent } from "../../shared/projects";
import { eventOf, readFrames, redialDelay, type StreamClock, watchProjectOn } from "./stream";

const PROJECT = "chan_01abc";
const THREAD = "cmsg_01abcROOT";
const STREAM = `https://api.anthropic.com/v1/code/channels/${PROJECT}/messages/stream`;

type Fields = { [key: string]: Json };
type Json = string | number | boolean | null | Json[] | Fields;

const frame = (event: string, data: Fields, id: string | null = null) => ({
  id,
  event,
  data: JSON.stringify(data),
});

describe("the event stream's parser", () => {
  it("reads ids, event names and data, skipping keepalive comments", () => {
    const read = readFrames(
      "",
      ':keepalive\n\nid: 41\nevent: session_activity\ndata: {"working":true}\n\nevent:caught_up\ndata:{}\n\n',
    );
    expect(read).toEqual({
      frames: [
        { id: "41", event: "session_activity", data: '{"working":true}' },
        { id: null, event: "caught_up", data: "{}" },
      ],
      pending: "",
    });
  });

  it("joins the data lines of one event, and reads CRLF line ends", () => {
    expect(readFrames("", "data: one\ndata: two\n\n").frames).toEqual([
      { id: null, event: "message", data: "one\ntwo" },
    ]);
    expect(readFrames("", "id: 5\r\nevent: thread_deleted\r\ndata: {}\r\n\r\n").frames).toEqual([
      { id: "5", event: "thread_deleted", data: "{}" },
    ]);
  });

  it("keeps an event that is split across chunks until its blank line arrives", () => {
    const whole = 'id: 9\nevent: channel_message\ndata: {"id":"cmsg_1"}\n\n';
    for (let cut = 1; cut < whole.length; cut++) {
      const first = readFrames("", whole.slice(0, cut));
      expect(first.frames).toEqual([]);
      const second = readFrames(first.pending, whole.slice(cut));
      expect(second).toEqual({
        frames: [{ id: "9", event: "channel_message", data: '{"id":"cmsg_1"}' }],
        pending: "",
      });
    }
    const crlf = "event: a\r\ndata: 1\r\n\r\nevent: b\r\ndata: 2\r\n\r\n";
    for (let cut = 1; cut < crlf.length; cut++) {
      const first = readFrames("", crlf.slice(0, cut));
      const second = readFrames(first.pending, crlf.slice(cut));
      expect([...first.frames, ...second.frames].map((read) => read.event)).toEqual(["a", "b"]);
    }
  });
});

describe("the event stream's events", () => {
  it("passes a new message on whole", () => {
    const event = eventOf(
      PROJECT,
      frame("channel_message", {
        id: "cmsg_01abcNEW",
        thread_root_id: THREAD,
        author_account_id: "user_1",
        body: "Hello",
        created_at: "2026-12-11T23:00:00Z",
      }),
    );
    expect(event).toMatchObject({
      projectId: PROJECT,
      type: "message",
      message: { id: "cmsg_01abcNEW", threadId: THREAD, body: "Hello", authorAccountId: "user_1" },
    });
    expect(eventOf(PROJECT, frame("channel_message", { body: "no id" }))).toEqual({
      projectId: PROJECT,
      type: "changed",
      threadId: null,
    });
  });

  it("reports a change with the thread it names, if it names one", () => {
    const changed = (threadId: string | null) => ({
      projectId: PROJECT,
      type: "changed",
      threadId,
    });
    expect(
      eventOf(PROJECT, frame("channel_message_updated", { id: "cmsg_2", thread_root_id: THREAD })),
    ).toEqual(changed(THREAD));
    expect(eventOf(PROJECT, frame("channel_message_updated", { id: "cmsg_2" }))).toEqual(
      changed(null),
    );
    expect(
      eventOf(PROJECT, frame("channel_message_reactions", { message_id: "cmsg_2", reactions: [] })),
    ).toEqual(changed(null));
    for (const name of [
      "channel_message_deleted",
      "thread_deleted",
      "thread_resolved",
      "thread_session_bound",
    ]) {
      expect(eventOf(PROJECT, frame(name, { thread_root_id: THREAD }))).toEqual(changed(THREAD));
    }
    expect(eventOf(PROJECT, { id: null, event: "thread_deleted", data: "not json" })).toEqual(
      changed(null),
    );
  });

  it("reports a session starting or stopping work, also from its private twin", () => {
    const working = { session_id: "cse_1", thread_root_id: THREAD, working: true, at: "now" };
    const activity = { projectId: PROJECT, type: "activity", sessionId: "cse_1" };
    expect(eventOf(PROJECT, frame("session_activity", working))).toEqual({
      ...activity,
      threadId: THREAD,
      working: true,
    });
    expect(
      eventOf(
        PROJECT,
        frame("private_session_activity", { ...working, thread_root_id: null, working: false }),
      ),
    ).toEqual({ ...activity, threadId: null, working: false });
    expect(eventOf(PROJECT, frame("session_activity", { working: true }))).toBeNull();
  });

  it("ignores every other event", () => {
    for (const name of [
      "caught_up",
      "session_partial_reply",
      "member_presence",
      "stream_closing",
      "message",
    ]) {
      expect(
        eventOf(PROJECT, frame(name, { thread_root_id: THREAD, session_id: "cse_1" })),
      ).toBeNull();
    }
  });
});

type Plan = "open" | "offline" | { status: number; retryAfter?: string };

function harness(...plan: Plan[]) {
  let now = 0;
  let nextTimer = 1;
  const timers = new Map<number, { at: number; run: () => void }>();
  const clock: StreamClock<number> = {
    now: () => now,
    random: () => 1,
    after(milliseconds, run) {
      nextTimer += 1;
      timers.set(nextTimer, { at: now + milliseconds, run });
      return nextTimer;
    },
    cancel: (timer) => {
      timers.delete(timer);
    },
  };
  const dials: {
    url: string;
    headers: Headers;
    aborted: boolean;
    push(text: string): void;
    end(): void;
  }[] = [];
  const encoder = new TextEncoder();
  const events: ProjectEvent[] = [];
  const settle = async () => {
    for (let turn = 0; turn < 5; turn++) await new Promise((resolve) => setImmediate(resolve));
  };
  const stream = watchProjectOn(clock, {
    projectId: PROJECT,
    signIn: async () => ({ accessToken: "token", organizationId: "org-1" }),
    onEvent: (event) => events.push(event),
    fetch: async (url, init) => {
      const answer = plan.shift() ?? "open";
      const { readable, writable } = new TransformStream<Uint8Array, Uint8Array>();
      const writer = writable.getWriter();
      const dial = {
        url: String(url),
        headers: new Headers(init?.headers),
        aborted: false,
        push: (text: string) => void writer.write(encoder.encode(text)),
        end: () => void writer.close(),
      };
      dials.push(dial);
      init?.signal?.addEventListener("abort", () => {
        dial.aborted = true;
        void writer.abort(new Error("aborted")).catch(() => undefined);
      });
      if (answer === "offline") throw new Error("offline");
      if (answer === "open") return new Response(readable);
      const headers = new Headers();
      if (answer.retryAfter !== undefined) headers.set("retry-after", answer.retryAfter);
      return new Response("{}", { status: answer.status, headers });
    },
  });
  return {
    dials,
    events,
    settle,
    stop: stream.stop,
    waits: () => [...timers.values()].map((timer) => timer.at - now).sort((a, b) => a - b),
    async advance(milliseconds: number) {
      now += milliseconds;
      for (const [id, timer] of Array.from(timers)) {
        if (timer.at > now) continue;
        timers.delete(id);
        timer.run();
      }
      await settle();
    },
  };
}

const live = (value: boolean) => ({ projectId: PROJECT, type: "live", live: value });

describe("watching a project", () => {
  it("opens at the tail, says it is live and forwards events", async () => {
    const watch = harness();
    await watch.settle();
    expect(watch.dials[0]?.url).toBe(`${STREAM}?caught_up=true&from=tail`);
    expect(watch.dials[0]?.headers.get("accept")).toBe("text/event-stream");
    expect(watch.dials[0]?.headers.get("authorization")).toBe("Bearer token");
    expect(watch.dials[0]?.headers.get("x-organization-uuid")).toBe("org-1");
    expect(watch.events).toEqual([live(true)]);
    watch.dials[0]?.push(
      `:keepalive\n\nevent: thread_resolved\ndata: {"thread_root_id":"${THREAD}"}\n`,
    );
    await watch.settle();
    expect(watch.events).toHaveLength(1);
    watch.dials[0]?.push("\n");
    await watch.settle();
    expect(watch.events[1]).toEqual({ projectId: PROJECT, type: "changed", threadId: THREAD });
    watch.stop();
  });

  it("says when the connection drops, then resumes after the last event it saw", async () => {
    const watch = harness();
    await watch.settle();
    watch.dials[0]?.push(
      'id: 17\nevent: caught_up\ndata: {}\n\nid: 18\nevent: session_activity\ndata: {"session_id":"cse_1","working":true}\n\n',
    );
    await watch.settle();
    watch.dials[0]?.end();
    await watch.settle();
    expect(watch.events).toEqual([
      live(true),
      { projectId: PROJECT, type: "activity", sessionId: "cse_1", threadId: null, working: true },
      live(false),
    ]);
    expect(watch.dials).toHaveLength(1);
    expect(watch.waits()).toEqual([2000]);
    await watch.advance(2000);
    expect(watch.dials[1]?.url).toBe(`${STREAM}?caught_up=true&from_id=18`);
    expect(watch.events.at(-1)).toEqual(live(true));
    watch.stop();
  });

  it("resumes from the id the server names when it closes the stream", async () => {
    const watch = harness();
    await watch.settle();
    watch.dials[0]?.push(
      'id: 3\nevent: caught_up\ndata: {}\n\nevent: stream_closing\ndata: {"last_event_id":"8","reason":"owner_changed"}\n\n',
    );
    watch.dials[0]?.end();
    await watch.settle();
    await watch.advance(2000);
    expect(watch.dials[1]?.url).toBe(`${STREAM}?caught_up=true&from_id=8`);
    watch.stop();
  });

  it("starts at the tail again when the server will not resume from the id it was given", async () => {
    const watch = harness("open", { status: 400 });
    await watch.settle();
    watch.dials[0]?.push("id: cmsg_01abcOLD\nevent: caught_up\ndata: {}\n\n");
    watch.dials[0]?.end();
    await watch.settle();
    await watch.advance(2000);
    expect(watch.dials[1]?.url).toBe(`${STREAM}?caught_up=true&from_id=cmsg_01abcOLD`);
    await watch.advance(4000);
    expect(watch.dials[2]?.url).toBe(`${STREAM}?caught_up=true&from=tail`);
    watch.stop();
  });

  it("redials a connection that has been silent for 35 seconds", async () => {
    const watch = harness();
    await watch.settle();
    await watch.advance(34_999);
    expect(watch.dials[0]?.aborted).toBe(false);
    watch.dials[0]?.push(":keepalive\n\n");
    await watch.settle();
    await watch.advance(34_999);
    expect(watch.dials[0]?.aborted).toBe(false);
    await watch.advance(1);
    expect(watch.dials[0]?.aborted).toBe(true);
    expect(watch.events).toEqual([live(true), live(false)]);
    expect(watch.waits()).toEqual([2000]);
    await watch.advance(2000);
    expect(watch.dials).toHaveLength(2);
    watch.stop();
  });

  it("redials when the server never answers a dial, without saying it was live", async () => {
    let asked = 0;
    const timers: (() => void)[] = [];
    const clock: StreamClock<number> = {
      now: () => 0,
      random: () => 1,
      after: (_milliseconds, run) => timers.push(run),
      cancel: () => undefined,
    };
    const events: ProjectEvent[] = [];
    const stream = watchProjectOn(clock, {
      projectId: PROJECT,
      signIn: async () => ({ accessToken: "token", organizationId: "org-1" }),
      onEvent: (event) => events.push(event),
      fetch: (_url, init) => {
        asked += 1;
        return new Promise((_resolve, reject) => {
          init?.signal?.addEventListener("abort", () => reject(new Error("aborted")));
        });
      },
    });
    await new Promise((resolve) => setImmediate(resolve));
    expect(asked).toBe(1);
    timers[0]?.();
    await new Promise((resolve) => setImmediate(resolve));
    expect(events).toEqual([]);
    expect(timers).toHaveLength(2);
    stream.stop();
  });

  it("waits longer after each failure, up to 30 seconds, and starts over once a connection has held", async () => {
    const offline: Plan[] = ["offline", "offline", "offline", "offline", "offline", "offline"];
    const watch = harness(...offline);
    await watch.settle();
    const waits: number[] = [];
    for (let failure = 0; failure < offline.length; failure++) {
      const [wait = 0] = watch.waits();
      waits.push(wait);
      await watch.advance(wait);
    }
    expect(waits).toEqual([2000, 4000, 8000, 16_000, 30_000, 30_000]);
    expect(watch.events).toEqual([live(true)]);
    watch.dials.at(-1)?.end();
    await watch.settle();
    expect(watch.waits()).toEqual([30_000]);
    await watch.advance(30_000);
    watch.dials.at(-1)?.push(":keepalive\n\n");
    await watch.advance(20_000);
    watch.dials.at(-1)?.push(":keepalive\n\n");
    await watch.advance(15_000);
    watch.dials.at(-1)?.end();
    await watch.settle();
    expect(watch.waits()).toEqual([2000]);
    watch.stop();
  });

  it("spreads the wait between half and the whole of it", () => {
    expect(redialDelay(0, 0)).toBe(1000);
    expect(redialDelay(0, 1)).toBe(2000);
    expect(redialDelay(2, 0.5)).toBe(6000);
    expect(redialDelay(10, 0)).toBe(15_000);
    expect(redialDelay(10, 1)).toBe(30_000);
  });

  it("waits as long as the server asks when it is busy", async () => {
    const watch = harness({ status: 429, retryAfter: "60" }, { status: 503, retryAfter: "900" });
    await watch.settle();
    expect(watch.waits()).toEqual([60_000]);
    await watch.advance(60_000);
    expect(watch.waits()).toEqual([300_000]);
    expect(watch.events).toEqual([]);
    watch.stop();
  });

  it("stops redialling after three refusals in a row", async () => {
    const watch = harness(
      { status: 404 },
      { status: 403 },
      { status: 500 },
      { status: 401 },
      { status: 410 },
      { status: 404 },
    );
    await watch.settle();
    for (let dial = 1; dial < 6; dial++) {
      expect(watch.dials).toHaveLength(dial);
      const [wait = 0] = watch.waits();
      await watch.advance(wait);
    }
    expect(watch.dials).toHaveLength(6);
    expect(watch.waits()).toEqual([]);
    expect(watch.events).toEqual([]);
  });

  it("closes the connection and stays quiet once stopped", async () => {
    const watch = harness();
    await watch.settle();
    watch.stop();
    await watch.settle();
    expect(watch.dials[0]?.aborted).toBe(true);
    expect(watch.events).toEqual([live(true)]);
    expect(watch.waits()).toEqual([]);

    const waiting = harness("offline");
    await waiting.settle();
    expect(waiting.waits()).toEqual([2000]);
    waiting.stop();
    expect(waiting.waits()).toEqual([]);
    expect(waiting.dials).toHaveLength(1);
  });

  it("refuses to watch an id that is not a project's", () => {
    expect(() => harness().stop()).not.toThrow();
    const clock: StreamClock<number> = {
      now: () => 0,
      random: () => 0,
      after: () => 0,
      cancel: () => undefined,
    };
    expect(() =>
      watchProjectOn(clock, {
        projectId: "../sessions",
        signIn: async () => ({ accessToken: "token", organizationId: "org-1" }),
        onEvent: () => undefined,
      }),
    ).toThrow("That is not a project id.");
  });
});
