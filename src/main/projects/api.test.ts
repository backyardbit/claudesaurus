import { describe, expect, it } from "vitest";
import { createProjectsClient } from "./api";
import { PROJECTS_INPUTS } from "./inputs";
import { noticeOf } from "./messages";
import { ProjectsSignInError, parseSignIn } from "./signIn";

const API = "https://api.anthropic.com";
const PROJECT = "chan_01abc";
const THREAD = "cmsg_01abcROOT";
const REPLY = "cmsg_01abcREPLY";
const PRESS = "press-0123456789abcdef";

type Answer = { status?: number; body?: Fields };
type Fields = { [key: string]: Json };
type Json = string | number | boolean | null | Json[] | Fields;

function clientAnswering(...answers: Answer[]) {
  const asked: { url: string; method: string; headers: Headers; body: string | null }[] = [];
  const client = createProjectsClient({
    signIn: async () => ({ accessToken: "token", organizationId: "org-1" }),
    fetch: async (url, init) => {
      asked.push({
        url: String(url),
        method: init?.method ?? "GET",
        headers: new Headers(init?.headers),
        body: init?.body ? String(init.body) : null,
      });
      const answer = answers[Math.min(asked.length, answers.length) - 1] ?? {};
      return new Response(answer.body === undefined ? "" : JSON.stringify(answer.body), {
        status: answer.status ?? 200,
      });
    },
  });
  const sent = (index = 0) => JSON.parse(asked[index]?.body ?? "null");
  return { client, asked, sent };
}

const notice = (body: Fields, state: Partial<Parameters<typeof noticeOf>[1]> = {}) =>
  noticeOf(JSON.stringify(body), { decision: null, card: null, ...state });

describe("the Claude Projects client's reads", () => {
  it("lists projects with the sign-in's token and organization", async () => {
    const { client, asked } = clientAnswering({
      body: {
        data: [
          {
            id: PROJECT,
            name: "Reports",
            topic: "",
            channel_session_id: "cse_1",
            membership: { account_id: "user_1", role: "owner" },
            last_activity_at: "2026-12-11T22:30:57Z",
            has_unread: true,
            needs_attention_thread_count: "2",
            archived_at: null,
            disabled_at: null,
          },
          { id: "chan_02", name: "Old", archived_at: "2026-11-01T00:00:00Z" },
        ],
      },
    });
    expect(await client.list({})).toEqual([
      {
        id: PROJECT,
        name: "Reports",
        topic: null,
        icon: null,
        color: null,
        coordinatorSessionId: "cse_1",
        viewerAccountId: "user_1",
        lastActivityAt: "2026-12-11T22:30:57Z",
        hasUnread: true,
        waitingCount: 2,
        closed: false,
      },
      {
        id: "chan_02",
        name: "Old",
        topic: null,
        icon: null,
        color: null,
        coordinatorSessionId: null,
        viewerAccountId: null,
        lastActivityAt: null,
        hasUnread: false,
        waitingCount: 0,
        closed: true,
      },
    ]);
    expect(asked[0]?.url).toBe(
      `${API}/v1/code/channels?scope=joined&limit=100&include_needs_attention_thread_count=true`,
    );
    expect(asked[0]?.method).toBe("GET");
    expect(asked[0]?.headers.get("authorization")).toBe("Bearer token");
    expect(asked[0]?.headers.get("x-organization-uuid")).toBe("org-1");
  });

  it("reads a page of the timeline and maps every field of a message", async () => {
    const { client, asked } = clientAnswering({
      body: {
        next_cursor: "17.abc",
        data: [
          {
            id: THREAD,
            thread_root_id: THREAD,
            client_message_id: "client-1",
            author_account_id: "user_1",
            body: "Start the report",
            created_at: "2026-12-11T19:43:42Z",
            edited_at: "2026-12-11T19:50:00Z",
            in_timeline: true,
            in_reply_to_message_id: "cmsg_01abcASKED",
            has_thread: true,
            display_name: "Quarterly report",
            thread_preview: "Drafting the summary",
            reply_count: "6",
            last_reply_at: "2026-12-11T20:00:00Z",
            thread_status: "working",
            resolved_at: "2026-12-11T21:00:00Z",
            remind_at: "2026-12-12T09:00:00Z",
            start_failure_code: "too_many_threads",
            has_unread: true,
            bound_sessions: [
              {
                id: "cse_2",
                title: "Write the report",
                status: "active",
                status_bucket: "working",
                current_step: "Draft",
                steps_completed: "5",
                steps_total: "9",
              },
              { title: "A session without an id" },
            ],
            attached_outputs: [
              {
                id: "cmsg_01abcOUT.0",
                filename: "run.csv",
                path: "out/run.csv",
                size_bytes: "53713",
              },
            ],
            attachments: [
              { file_id: "file_1", filename: "chart.png", mime_type: "image/png" },
              { id: "file_2", filename: "notes.txt" },
              { filename: "nameless.bin" },
            ],
            reactions: [
              { emoji: "+1", glyph: "👍", count: "2", viewer_reacted: true },
              { emoji: "eyes", count: "1" },
            ],
          },
          {
            id: REPLY,
            thread_root_id: THREAD,
            author_session_id: "cse_2",
            body: "On it",
            created_at: "2026-12-11T19:44:00Z",
            thread_status: "idle",
          },
        ],
      },
    });
    const page = await client.timeline({ projectId: PROJECT, cursor: "16.xyz" });
    expect(asked[0]?.url).toBe(
      `${API}/v1/code/channels/${PROJECT}/timeline?limit=40&cursor=16.xyz`,
    );
    expect(page.nextCursor).toBe("17.abc");
    expect(page.messages[0]).toEqual({
      id: THREAD,
      threadId: THREAD,
      clientMessageId: "client-1",
      authorAccountId: "user_1",
      sessionId: null,
      body: "Start the report",
      notice: null,
      createdAt: "2026-12-11T19:43:42Z",
      editedAt: "2026-12-11T19:50:00Z",
      inTimeline: true,
      inReplyToId: "cmsg_01abcASKED",
      isThread: true,
      displayName: "Quarterly report",
      preview: "Drafting the summary",
      replyCount: 6,
      lastReplyAt: "2026-12-11T20:00:00Z",
      threadStatus: "working",
      resolvedAt: "2026-12-11T21:00:00Z",
      remindAt: "2026-12-12T09:00:00Z",
      startFailed: true,
      hasUnread: true,
      sessions: [
        {
          id: "cse_2",
          title: "Write the report",
          bucket: "working",
          currentStep: "Draft",
          stepsCompleted: 5,
          stepsTotal: 9,
        },
      ],
      files: [
        { id: "cmsg_01abcOUT.0", filename: "run.csv", path: "out/run.csv", sizeBytes: 53713 },
      ],
      attachments: [
        { id: "file_1", filename: "chart.png", mimeType: "image/png" },
        { id: "file_2", filename: "notes.txt", mimeType: null },
      ],
      reactions: [
        { emoji: "👍", count: 2, mine: true },
        { emoji: "eyes", count: 1, mine: false },
      ],
    });
    expect(page.messages[1]).toMatchObject({
      id: REPLY,
      threadId: THREAD,
      authorAccountId: null,
      sessionId: "cse_2",
      inTimeline: false,
      isThread: false,
      threadStatus: null,
      startFailed: false,
      replyCount: 0,
    });
    await client.timeline({ projectId: PROJECT, cursor: null });
    expect(asked[1]?.url).toBe(`${API}/v1/code/channels/${PROJECT}/timeline?limit=40`);
  });

  it("gathers thread roots across pages until the server has no more", async () => {
    const root = (id: string) => ({ id, created_at: "2026-12-01T00:00:00Z", has_thread: true });
    const { client, asked } = clientAnswering(
      { body: { data: [root("cmsg_1")], next_cursor: "p2" } },
      { body: { data: [root("cmsg_2")] } },
    );
    const roots = await client.threadRoots({ projectId: PROJECT });
    expect(roots.threads.map((thread) => thread.id)).toEqual(["cmsg_1", "cmsg_2"]);
    expect(roots.truncated).toBe(false);
    expect(asked.map((request) => request.url)).toEqual([
      `${API}/v1/code/channels/${PROJECT}/timeline?limit=200&thread_roots_only=true`,
      `${API}/v1/code/channels/${PROJECT}/timeline?limit=200&thread_roots_only=true&cursor=p2`,
    ]);
  });

  it("stops after five pages of thread roots and says the list is cut", async () => {
    let page = 0;
    const client = createProjectsClient({
      signIn: async () => ({ accessToken: "token", organizationId: "org-1" }),
      fetch: async () => {
        page += 1;
        return new Response(
          JSON.stringify({
            data: [{ id: `cmsg_${page}`, created_at: "2026-12-01T00:00:00Z" }],
            next_cursor: `p${page + 1}`,
          }),
        );
      },
    });
    const roots = await client.threadRoots({ projectId: PROJECT });
    expect(page).toBe(5);
    expect(roots.threads).toHaveLength(5);
    expect(roots.truncated).toBe(true);
  });

  it("reads one thread, oldest first as the server sends it", async () => {
    const { client, asked } = clientAnswering({
      body: {
        data: [
          { id: THREAD, created_at: "2026-12-11T10:00:00Z" },
          { id: REPLY, thread_root_id: THREAD, created_at: "2026-12-11T10:01:00Z" },
        ],
      },
    });
    const messages = await client.thread({ projectId: PROJECT, threadId: THREAD });
    expect(messages.map((message) => [message.id, message.threadId])).toEqual([
      [THREAD, THREAD],
      [REPLY, THREAD],
    ]);
    expect(asked[0]?.url).toBe(`${API}/v1/code/channels/${PROJECT}/threads/${THREAD}`);
  });

  it("lists pull requests and artifacts", async () => {
    const pulls = clientAnswering({
      body: {
        data: [
          {
            url: "https://github.com/acme/site/pull/12",
            title: "Fix the footer",
            repo: "acme/site",
            number: 12,
            state: "merged",
            additions: 4,
            deletions: 1,
            thread_root_id: THREAD,
            updated_at: "2026-12-10T08:00:00Z",
          },
          { title: "A row without a url or number" },
        ],
      },
    });
    expect(await pulls.client.pullRequests({ projectId: PROJECT })).toEqual([
      {
        url: "https://github.com/acme/site/pull/12",
        title: "Fix the footer",
        repository: "acme/site",
        number: 12,
        state: "merged",
        additions: 4,
        deletions: 1,
        threadId: THREAD,
        updatedAt: "2026-12-10T08:00:00Z",
      },
    ]);
    expect(pulls.asked[0]?.url).toBe(`${API}/v1/code/channels/${PROJECT}/pull_requests?limit=50`);

    const artifacts = clientAnswering({
      body: {
        data: [
          {
            slug: "a1b2",
            title: "Footer design",
            url: "https://claude.ai/artifact/a1b2",
            updated_at: "2026-12-09T08:00:00Z",
            thread_ids: [THREAD],
          },
        ],
      },
    });
    expect(await artifacts.client.artifacts({ projectId: PROJECT })).toEqual([
      {
        id: "a1b2",
        title: "Footer design",
        url: "https://claude.ai/artifact/a1b2",
        updatedAt: "2026-12-09T08:00:00Z",
        threadIds: [THREAD],
      },
    ]);
    expect(artifacts.asked[0]?.url).toBe(`${API}/v1/code/channels/${PROJECT}/artifacts?limit=50`);
  });

  it("lists every file, following the cursor until it comes back empty", async () => {
    const { client, asked, sent } = clientAnswering(
      {
        body: {
          entries: [{ path: "out", is_directory: true, size_bytes: "0", created_at: "2026-12-01" }],
          cursor: "next",
        },
      },
      { body: { entries: [{ path: "out/run.csv", size_bytes: "502" }], cursor: "" } },
    );
    expect(await client.files({ projectId: PROJECT })).toEqual({
      entries: [
        { path: "out", isDirectory: true, sizeBytes: 0, createdAt: "2026-12-01" },
        { path: "out/run.csv", isDirectory: false, sizeBytes: 502, createdAt: null },
      ],
      truncated: false,
    });
    expect(asked.map((request) => [request.method, request.url])).toEqual([
      ["POST", `${API}/v1/code/channels/${PROJECT}/files:list`],
      ["POST", `${API}/v1/code/channels/${PROJECT}/files:list`],
    ]);
    expect(asked[0]?.headers.get("content-type")).toBe("application/json");
    expect(sent(0)).toEqual({ recursive: true, limit: 500 });
    expect(sent(1)).toEqual({ recursive: true, limit: 500, cursor: "next" });
  });

  it("stops after four pages of files and says the listing is cut", async () => {
    let page = 0;
    const client = createProjectsClient({
      signIn: async () => ({ accessToken: "token", organizationId: "org-1" }),
      fetch: async () => {
        page += 1;
        return new Response(
          JSON.stringify({ entries: [{ path: `f${page}` }], cursor: `c${page}` }),
        );
      },
    });
    const listing = await client.files({ projectId: PROJECT });
    expect(page).toBe(4);
    expect(listing.entries).toHaveLength(4);
    expect(listing.truncated).toBe(true);
  });

  it("opens a file as text, cutting one that is too long", async () => {
    const short = clientAnswering({
      body: { type: "text", content: "a,b\n1,2\n", filename: "run.csv", size_bytes: "8" },
    });
    expect(await short.client.openFile({ projectId: PROJECT, path: "out/run.csv" })).toEqual({
      filename: "run.csv",
      kind: "text",
      content: "a,b\n1,2\n",
      truncated: false,
    });
    expect(short.asked[0]?.method).toBe("POST");
    expect(short.asked[0]?.url).toBe(`${API}/v1/code/channels/${PROJECT}/files:open`);
    expect(short.sent()).toEqual({ path: "out/run.csv" });

    const long = clientAnswering({ body: { type: "text", content: "x".repeat(400_001) } });
    const preview = await long.client.openFile({ projectId: PROJECT, path: "out/big.log" });
    expect(preview).toMatchObject({ filename: "big.log", kind: "text", truncated: true });
    expect(preview.kind === "text" && preview.content.length).toBe(400_000);

    const binary = clientAnswering({ body: { type: "download", data: "AAAA" } });
    expect(await binary.client.openFile({ projectId: PROJECT, path: "out/photo.png" })).toEqual({
      filename: "photo.png",
      kind: "unsupported",
    });
  });

  it("opens a thread's output by its id", async () => {
    const { client, asked } = clientAnswering({
      body: { type: "text", content: "done", filename: "summary.md" },
    });
    expect(await client.openOutput({ projectId: PROJECT, outputId: "cmsg_01abcOUT.3" })).toEqual({
      filename: "summary.md",
      kind: "text",
      content: "done",
      truncated: false,
    });
    expect(asked[0]?.method).toBe("GET");
    expect(asked[0]?.url).toBe(
      `${API}/v1/code/channels/${PROJECT}/attached_outputs/cmsg_01abcOUT.3`,
    );
    const large = clientAnswering({ body: { type: "unsupported", reason: "too_large" } });
    expect(
      await large.client.openOutput({ projectId: PROJECT, outputId: "cmsg_01abcOUT.3" }),
    ).toEqual({ filename: "cmsg_01abcOUT.3", kind: "unsupported" });
  });

  it("joins the project's own routines with the account's triggers that name it", async () => {
    const trigger = (id: string, project: string | null) => ({
      id,
      name: `Routine ${id}`,
      cron_expression: "0 9 * * 1",
      enabled: true,
      next_run_at: "2026-12-14T09:00:00Z",
      last_fired_at: "2026-12-07T09:00:00Z",
      hearth_channel_id: project,
    });
    const { client, asked } = clientAnswering(
      { body: { routines: [trigger("trig_1", null), { name: "No id" }], offers: [{ key: "x" }] } },
      {
        body: {
          data: [
            trigger("trig_1", PROJECT),
            trigger("trig_2", PROJECT),
            trigger("trig_3", "chan_other"),
            trigger("trig_4", null),
          ],
        },
      },
    );
    expect(await client.routines({ projectId: PROJECT })).toEqual([
      {
        id: "trig_1",
        name: "Routine trig_1",
        schedule: "0 9 * * 1",
        enabled: true,
        nextRunAt: "2026-12-14T09:00:00Z",
        lastRunAt: "2026-12-07T09:00:00Z",
      },
      expect.objectContaining({ id: "trig_2" }),
    ]);
    expect(asked[0]?.url).toBe(`${API}/v1/code/channels/${PROJECT}/routines`);
    expect(asked[0]?.headers.get("anthropic-beta")).toBeNull();
    expect(asked[1]?.url).toBe(
      `${API}/v1/code/triggers?limit=100&exclude_session_bound_one_shots=true`,
    );
    expect(asked[1]?.headers.get("anthropic-beta")).toBe("ccr-triggers-2026-01-30");
  });

  it("keeps the routines one source gave when the other is refused", async () => {
    const own = clientAnswering(
      { body: { routines: [{ id: "trig_1", name: "Digest", enabled: false }] } },
      { status: 400, body: { error: { message: "beta not enabled" } } },
    );
    expect(await own.client.routines({ projectId: PROJECT })).toEqual([
      {
        id: "trig_1",
        name: "Digest",
        schedule: "",
        enabled: false,
        nextRunAt: null,
        lastRunAt: null,
      },
    ]);
    const neither = clientAnswering({ status: 500, body: { error: { message: "down" } } });
    await expect(neither.client.routines({ projectId: PROJECT })).rejects.toThrow("down");
  });

  it("reads the project's settings", async () => {
    const { client, asked } = clientAnswering({
      body: {
        config: {
          system_prompt_addendum: "Write plainly.",
          default_model: "claude-opus-5-5",
          default_source_urls: ["https://github.com/acme/site"],
          memory_enabled: true,
        },
      },
    });
    expect(await client.settings({ projectId: PROJECT })).toEqual({
      instructions: "Write plainly.",
      model: "claude-opus-5-5",
      repositories: ["https://github.com/acme/site"],
      memoryEnabled: true,
    });
    expect(asked[0]?.url).toBe(`${API}/v1/code/channels/${PROJECT}/config`);
  });
});

describe("the Claude Projects client's writes", () => {
  it("sends a message to the project chat, and a reply into a thread", async () => {
    const { client, asked, sent } = clientAnswering({
      body: {
        message_id: REPLY,
        thread_root_id: THREAD,
        created_at: "2026-12-11T23:00:00Z",
        delivery_blocked_reason: "proof_too_weak",
      },
    });
    expect(
      await client.send({
        projectId: PROJECT,
        threadId: null,
        body: "Hello",
        clientMessageId: "c-1",
      }),
    ).toEqual({
      messageId: REPLY,
      threadId: THREAD,
      createdAt: "2026-12-11T23:00:00Z",
      blocked: "proof_too_weak",
    });
    expect(asked[0]?.method).toBe("POST");
    expect(asked[0]?.url).toBe(`${API}/v1/code/channels/${PROJECT}/messages`);
    expect(sent(0)).toEqual({ body: "Hello", client_message_id: "c-1" });

    await client.send({
      projectId: PROJECT,
      threadId: THREAD,
      body: "More",
      clientMessageId: "c-2",
    });
    expect(sent(1)).toEqual({
      body: "More",
      client_message_id: "c-2",
      reply_to_message_id: THREAD,
    });
  });

  it("does not send again by itself when a send fails or comes back without an id", async () => {
    const refused = clientAnswering({
      status: 429,
      body: { error: { message: "You're sending messages too quickly.", reason: "rate_limited" } },
    });
    await expect(
      refused.client.send({ projectId: PROJECT, threadId: null, body: "Hi", clientMessageId: "c" }),
    ).rejects.toThrow("Claude's servers refused the request: You're sending messages too quickly.");
    expect(refused.asked).toHaveLength(1);

    const empty = clientAnswering({});
    await expect(
      empty.client.send({ projectId: PROJECT, threadId: null, body: "Hi", clientMessageId: "c" }),
    ).rejects.toThrow("a form this viewer cannot read");
    expect(empty.asked).toHaveLength(1);
  });

  it("answers a decision with exactly an option or a skip", async () => {
    const { client, asked, sent } = clientAnswering(
      { body: { already_decided: true, option_index: 1 } },
      {},
    );
    expect(
      await client.choose({ projectId: PROJECT, decisionId: THREAD, choice: { optionIndex: 1 } }),
    ).toEqual({ alreadyDecided: true });
    expect(asked[0]?.method).toBe("POST");
    expect(asked[0]?.url).toBe(`${API}/v1/code/channels/${PROJECT}/decisions/${THREAD}/choose`);
    expect(sent(0)).toEqual({ option_index: 1 });
    expect(
      await client.choose({ projectId: PROJECT, decisionId: THREAD, choice: { skip: true } }),
    ).toEqual({ alreadyDecided: false });
    expect(sent(1)).toEqual({ skip: true });
  });

  it("presses a card's button, taking an empty answer as success", async () => {
    const { client, asked, sent } = clientAnswering({});
    expect(
      await client.press({
        projectId: PROJECT,
        messageId: REPLY,
        actionId: "approve",
        pressId: PRESS,
      }),
    ).toBeNull();
    expect(asked[0]?.method).toBe("POST");
    expect(asked[0]?.url).toBe(
      `${API}/v1/code/channels/${PROJECT}/messages/${REPLY}/actions/approve/press`,
    );
    expect(sent()).toEqual({
      channel_id: PROJECT,
      message_id: REPLY,
      action_id: "approve",
      press_id: PRESS,
    });
  });

  it("resolves or renames a thread with only the fields given", async () => {
    const { client, asked, sent } = clientAnswering({
      body: {
        message: {
          id: THREAD,
          created_at: "2026-12-11T10:00:00Z",
          has_thread: true,
          thread_status: "resolved",
          display_name: "Footer",
          resolved_at: "2026-12-11T23:00:00Z",
        },
      },
    });
    const resolved = await client.updateThread({
      projectId: PROJECT,
      threadId: THREAD,
      resolved: true,
    });
    expect(resolved).toMatchObject({
      id: THREAD,
      threadStatus: "resolved",
      displayName: "Footer",
      resolvedAt: "2026-12-11T23:00:00Z",
    });
    expect(asked[0]?.method).toBe("PATCH");
    expect(asked[0]?.url).toBe(`${API}/v1/code/channels/${PROJECT}/threads/${THREAD}`);
    expect(sent(0)).toEqual({ resolved: true });
    await client.updateThread({ projectId: PROJECT, threadId: THREAD, displayName: "Footer" });
    expect(sent(1)).toEqual({ display_name: "Footer" });
    await client.updateThread({
      projectId: PROJECT,
      threadId: THREAD,
      resolved: false,
      displayName: "F",
    });
    expect(sent(2)).toEqual({ resolved: false, display_name: "F" });
  });

  it("reads the thread again when an update answers with nothing", async () => {
    const { client, asked } = clientAnswering(
      {},
      { body: { data: [{ id: THREAD, created_at: "2026-12-11T10:00:00Z", has_thread: true }] } },
    );
    const updated = await client.updateThread({
      projectId: PROJECT,
      threadId: THREAD,
      resolved: true,
    });
    expect(updated.id).toBe(THREAD);
    expect(asked.map((request) => request.method)).toEqual(["PATCH", "GET"]);
  });

  it("marks the chat or a thread read, and rewinds to mark it unread", async () => {
    const { client, asked, sent } = clientAnswering({
      body: { read_state: { last_read_at: "now" } },
    });
    const none = { threadId: null, lastReadMessageId: null, unread: false };
    expect(await client.markRead({ projectId: PROJECT, ...none })).toBeNull();
    expect(asked[0]?.method).toBe("POST");
    expect(asked[0]?.url).toBe(`${API}/v1/code/channels/${PROJECT}/mark_read`);
    expect(sent(0)).toEqual({});
    await client.markRead({ projectId: PROJECT, ...none, threadId: THREAD });
    expect(sent(1)).toEqual({ thread_id: THREAD });
    await client.markRead({ projectId: PROJECT, ...none, lastReadMessageId: REPLY, unread: true });
    expect(sent(2)).toEqual({ last_read_message_id: REPLY, allow_rewind: true });
  });
});

describe("what the Claude Projects client refuses", () => {
  it("refuses ids and paths that could change the URL before asking the server", async () => {
    const { client, asked } = clientAnswering({ body: {} });
    const none = { threadId: null, lastReadMessageId: null, unread: false };
    await expect(client.threadRoots({ projectId: "../sessions" })).rejects.toThrow(
      "That is not a project id.",
    );
    await expect(client.thread({ projectId: PROJECT, threadId: "x/../y" })).rejects.toThrow(
      "That is not a thread id.",
    );
    await expect(
      client.send({ projectId: PROJECT, threadId: "chan_1", body: "Hi", clientMessageId: "c" }),
    ).rejects.toThrow("That is not a thread id.");
    await expect(
      client.choose({ projectId: PROJECT, decisionId: "1/choose?x", choice: { skip: true } }),
    ).rejects.toThrow("That is not a decision id.");
    await expect(
      client.press({ projectId: PROJECT, messageId: REPLY, actionId: "a/b", pressId: PRESS }),
    ).rejects.toThrow("That is not a button id.");
    await expect(
      client.press({ projectId: PROJECT, messageId: REPLY, actionId: "approve", pressId: "short" }),
    ).rejects.toThrow("That is not a press id.");
    await expect(
      client.markRead({ projectId: PROJECT, ...none, lastReadMessageId: "nope" }),
    ).rejects.toThrow("That is not a message id.");
    for (const outputId of [THREAD, "cmsg_01abcOUT.x", "cmsg_01abcOUT.0/media", "file.0"]) {
      await expect(client.openOutput({ projectId: PROJECT, outputId })).rejects.toThrow(
        "That is not a file id.",
      );
    }
    for (const path of ["", "/etc/passwd", "../other", "out/../../other", "out\\..\\x"]) {
      await expect(client.openFile({ projectId: PROJECT, path })).rejects.toThrow(
        "That is not a path inside the project's files.",
      );
    }
    expect(asked).toEqual([]);
  });

  it("reports the server's message, or its reason, when it refuses", async () => {
    const refused = clientAnswering({
      status: 400,
      body: { error: { message: "this action is not available" } },
    });
    await expect(refused.client.list({})).rejects.toThrow(
      "Claude's servers refused the request: this action is not available.",
    );
    const reasoned = clientAnswering({
      status: 409,
      body: { error: { reason: "decision_revised" } },
    });
    await expect(reasoned.client.list({})).rejects.toThrow(
      "Claude's servers refused the request: decision_revised.",
    );
    const bare = clientAnswering({ status: 502 });
    await expect(bare.client.list({})).rejects.toThrow("refused the request: status 502.");
    const signedOut = clientAnswering({ status: 401, body: {} });
    await expect(signedOut.client.list({})).rejects.toThrow("sign-in was refused");
    const changed = clientAnswering({ body: { projects: [] } });
    await expect(changed.client.list({})).rejects.toThrow("a form this viewer cannot read");
  });

  it("refuses a request from the page that is not in a method's form", () => {
    expect(PROJECTS_INPUTS.list.safeParse({}).success).toBe(true);
    expect(PROJECTS_INPUTS.timeline.safeParse({ projectId: PROJECT }).success).toBe(false);
    expect(
      PROJECTS_INPUTS.send.safeParse({ projectId: PROJECT, threadId: null, body: 7 }).success,
    ).toBe(false);
    const choice = (value: Fields) =>
      PROJECTS_INPUTS.choose.safeParse({ projectId: PROJECT, decisionId: THREAD, choice: value });
    expect(choice({ optionIndex: 0 }).success).toBe(true);
    expect(choice({ optionIndex: -1 }).success).toBe(false);
    expect(choice({ skip: false }).success).toBe(false);
    expect(
      PROJECTS_INPUTS.updateThread.safeParse({
        projectId: PROJECT,
        threadId: THREAD,
        resolved: "yes",
      }).success,
    ).toBe(false);
  });
});

describe("a server notice", () => {
  it("reads a status as a title and its steps", () => {
    expect(
      notice({
        kind: "status",
        text: "Checking the footer\n\n✓ Read the page\n✔️ Found the bug\n✅ Wrote a fix\n✱ Running tests\n○ Open a pull request\n◯ Ask for review\n• Merge\nLoose line",
      }),
    ).toEqual({
      kind: "status",
      title: "Checking the footer",
      steps: [
        { state: "done", text: "Read the page" },
        { state: "done", text: "Found the bug" },
        { state: "done", text: "Wrote a fix" },
        { state: "active", text: "Running tests" },
        { state: "pending", text: "Open a pull request" },
        { state: "pending", text: "Ask for review" },
        { state: "pending", text: "Merge" },
        { state: "pending", text: "Loose line" },
      ],
    });
  });

  const asked = {
    kind: "activity",
    tool: "ask_decision",
    text: "Asked a question",
    decision: {
      version: 1,
      question: "Ship today?",
      options: [
        { label: "Ship", consequence: "It goes out now." },
        { label: "Wait", consequence: "" },
      ],
      recommended: 0,
      reason: "Tests pass.",
    },
  };
  const decision = {
    question: "Ship today?",
    options: [
      { label: "Ship", consequence: "It goes out now." },
      { label: "Wait", consequence: null },
    ],
    recommended: 0,
    reason: "Tests pass.",
  };

  it("reads a question as a decision that is open, withdrawn or answered", () => {
    const state = (
      decisionState: Partial<NonNullable<Parameters<typeof noticeOf>[1]["decision"]>>,
    ) => ({
      decision: { type: null, reason: null, option_index: null, ...decisionState },
    });
    expect(notice(asked)).toEqual({ kind: "decision", decision, outcome: null });
    expect(notice(asked, state({ type: "closed", reason: "withdrawn" }))).toMatchObject({
      outcome: "withdrawn",
    });
    expect(notice(asked, state({ type: "closed" }))).toMatchObject({ outcome: "closed" });
    expect(notice(asked, state({ type: "chosen", option_index: 1 }))).toMatchObject({
      outcome: "Wait",
    });
    expect(notice(asked, state({ type: "chosen", option_index: 9 }))).toMatchObject({
      outcome: "answered",
    });
    expect(notice(asked, state({ type: "skipped" }))).toMatchObject({ outcome: "closed" });
    expect(notice(asked, state({ type: "open" }))).toMatchObject({ outcome: null });
    expect(notice({ ...asked, decision: { question: "No options" } })).toEqual({
      kind: "text",
      text: "Asked a question",
    });
  });

  it("reads the decision's state from the message that carries it", async () => {
    const { client } = clientAnswering({
      body: {
        data: [
          {
            id: REPLY,
            server_notice: true,
            body: JSON.stringify(asked),
            created_at: "2026-12-11",
            decision_state: { type: "chosen", option_index: 0, at: "2026-12-11" },
          },
          {
            id: "cmsg_01abcCARD",
            server_notice: true,
            body: JSON.stringify({
              kind: "widget",
              family: "blocks",
              text: "Ship today?",
              input: { blocks: [{ type: "header", text: "Ship today?" }] },
            }),
            created_at: "2026-12-11",
            card_state: { open: false, status: "closed" },
          },
        ],
      },
    });
    const [question, card] = await client.thread({ projectId: PROJECT, threadId: THREAD });
    expect(question?.body).toBe("");
    expect(question?.notice).toEqual({ kind: "decision", decision, outcome: "Ship" });
    expect(card?.notice).toMatchObject({ kind: "card", open: false });
  });

  it("hides the notices the app never draws", () => {
    for (const tool of ["decide", "resolve_project_proposal", "resolve_project_setup"]) {
      expect(notice({ kind: "activity", tool, text: "Closed a card" })).toEqual({ kind: "hidden" });
    }
    for (const kind of [
      "attached_outputs_updated",
      "recap",
      "thread_progress",
      "browser_window",
      "queued",
    ]) {
      expect(notice({ kind, text: "Not for people" })).toEqual({ kind: "hidden" });
    }
    expect(notice({ kind: "thread_started", text: "Created a thread.", retracted: true })).toEqual({
      kind: "hidden",
    });
    expect(notice({ kind: "suggested_replies", text: "" })).toEqual({ kind: "hidden" });
  });

  it("reads other activity with its detail and the thread it points at", () => {
    expect(
      notice({
        kind: "activity",
        tool: "send_message",
        text: "From coordinator",
        content: "Please also update the header.",
        thread_root_id: THREAD,
      }),
    ).toEqual({
      kind: "activity",
      tool: "send_message",
      text: "From coordinator",
      detail: "Please also update the header.",
      threadId: THREAD,
    });
    expect(
      notice({
        kind: "activity",
        text: "Did something",
        link_thread_id: REPLY,
        thread_root_id: THREAD,
      }),
    ).toEqual({
      kind: "activity",
      tool: null,
      text: "Did something",
      detail: null,
      threadId: REPLY,
    });
  });

  it("reads routing, a started thread and an error", () => {
    expect(
      notice({
        kind: "message_routed",
        text: "Routed to a thread.",
        thread_root_id: THREAD,
        message_ids: [REPLY],
      }),
    ).toEqual({ kind: "routed", threadId: THREAD, messageIds: [REPLY] });
    expect(
      notice({ kind: "thread_started", text: "Created a thread.", thread_root_id: THREAD }),
    ).toEqual({
      kind: "thread-started",
      threadId: THREAD,
    });
    expect(notice({ kind: "error", text: "Thread couldn't start", code: "start_failed" })).toEqual({
      kind: "error",
      text: "Thread couldn't start",
    });
  });

  it("reads a card's blocks, dropping the ones it does not know", () => {
    const card = notice({
      kind: "widget",
      family: "blocks",
      widget: "card",
      text: "Deploy summary",
      input: {
        blocks: [
          {
            type: "header",
            text: "Deploy",
            accessory: { type: "badge", text: "Sent", tone: "positive" },
          },
          {
            type: "section",
            text: { type: "link", text: "Release notes", url: "https://example.com/notes" },
            label: "Notes",
            accessory: { type: "button", id: "open", label: "Open", style: "primary" },
          },
          { type: "context", text: { type: "time", at: "2026-12-11T23:00:00Z", style: "clock" } },
          { type: "fields", fields: [{ label: "Region", value: "eu", tone: "neutral" }] },
          { type: "columns", columns: [{ label: "Errors", value: "0" }, { value: "ok" }] },
          {
            type: "table",
            headers: ["Step", "Time"],
            rows: [
              ["Build", "40s"],
              ["Test", "2m"],
            ],
          },
          { type: "progress", value: 3, max: 5, label: "Steps" },
          { type: "divider" },
          {
            type: "actions",
            elements: [
              { type: "button", id: "approve", label: "Approve", style: "primary" },
              { type: "button", id: "reject", label: "Reject", style: "danger" },
              { type: "button", id: "later", label: "Later", style: "odd" },
              { type: "link", label: "Not a button" },
            ],
          },
          { type: "route", title: "A flight" },
          { type: "day_row", title: "Monday" },
        ],
      },
    });
    expect(card).toEqual({
      kind: "card",
      text: "Deploy summary",
      open: true,
      decisionThreadId: null,
      blocks: [
        { type: "header", text: "Deploy" },
        { type: "context", text: "Sent" },
        { type: "section", text: "[Release notes](https://example.com/notes)", label: "Notes" },
        { type: "actions", buttons: [{ id: "open", label: "Open", style: "primary" }] },
        { type: "context", text: "2026-12-11T23:00:00Z" },
        { type: "fields", fields: [{ label: "Region", value: "eu", tone: "neutral" }] },
        {
          type: "fields",
          fields: [
            { label: "Errors", value: "0", tone: null },
            { label: null, value: "ok", tone: null },
          ],
        },
        {
          type: "table",
          headers: ["Step", "Time"],
          rows: [
            ["Build", "40s"],
            ["Test", "2m"],
          ],
        },
        { type: "progress", value: 3, max: 5, label: "Steps" },
        { type: "divider" },
        {
          type: "actions",
          buttons: [
            { id: "approve", label: "Approve", style: "primary" },
            { id: "reject", label: "Reject", style: "danger" },
            { id: "later", label: "Later", style: "default" },
          ],
        },
      ],
    });
  });

  it("falls back to the text for a card with nothing it can draw, and for unknown notices", () => {
    expect(
      notice({
        kind: "widget",
        family: "blocks",
        text: "A flight",
        input: { blocks: [{ type: "route" }] },
      }),
    ).toEqual({ kind: "text", text: "A flight" });
    expect(notice({ kind: "widget", family: "visualize", text: "A chart" })).toEqual({
      kind: "text",
      text: "A chart",
    });
    expect(notice({ kind: "thread_session", text: "Laptop joined" })).toEqual({
      kind: "text",
      text: "Laptop joined",
    });
    expect(noticeOf("plain", { decision: null, card: null })).toEqual({
      kind: "text",
      text: "plain",
    });
    expect(noticeOf('["not", "a notice"]', { decision: null, card: null })).toEqual({
      kind: "text",
      text: '["not", "a notice"]',
    });
  });
});

describe("Claude Code's stored sign-in", () => {
  const account = JSON.stringify({ oauthAccount: { organizationUuid: "org-1" } });
  const credentials = (expiresAt: number) =>
    JSON.stringify({ claudeAiOauth: { accessToken: "token", expiresAt } });

  it("gives the token and the organization", () => {
    expect(parseSignIn(credentials(2000), account, 1000)).toEqual({
      accessToken: "token",
      organizationId: "org-1",
    });
  });

  it("explains a missing, expired or organization-less sign-in", () => {
    expect(() => parseSignIn("", account, 1000)).toThrow(ProjectsSignInError);
    expect(() => parseSignIn("", account, 1000)).toThrow("not signed in to claude.ai");
    expect(() => parseSignIn(credentials(1000), account, 1000)).toThrow("has expired");
    expect(() => parseSignIn(credentials(2000), "{}", 1000)).toThrow("names no organization");
  });
});
