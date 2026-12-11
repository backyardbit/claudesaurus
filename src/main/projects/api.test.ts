import { describe, expect, it } from "vitest";
import { createProjectsClient } from "./api";
import { ProjectsSignInError, parseSignIn } from "./signIn";

const PROJECT = "chan_01abc";
const THREAD = "cmsg_01abcROOT";

function clientAnswering(status: number, body: string) {
  const asked: { url: string; headers: Headers }[] = [];
  const client = createProjectsClient({
    signIn: async () => ({ accessToken: "token", organizationId: "org-1" }),
    fetch: async (url, init) => {
      asked.push({ url: String(url), headers: new Headers(init?.headers) });
      return new Response(body, { status });
    },
  });
  return { client, asked };
}

describe("the Claude Projects client", () => {
  it("lists projects with the sign-in's token and organization", async () => {
    const { client, asked } = clientAnswering(
      200,
      JSON.stringify({
        data: [
          {
            id: PROJECT,
            name: "Reports",
            topic: "",
            channel_session_id: "cse_1",
            last_activity_at: "2026-12-11T22:30:57Z",
            has_unread: true,
            archived_at: null,
            disabled_at: null,
          },
          { id: "chan_02", name: "Old", archived_at: "2026-11-01T00:00:00Z" },
        ],
      }),
    );
    expect(await client.list({})).toEqual([
      {
        id: PROJECT,
        name: "Reports",
        topic: null,
        coordinatorSessionId: "cse_1",
        lastActivityAt: "2026-12-11T22:30:57Z",
        hasUnread: true,
        closed: false,
      },
      {
        id: "chan_02",
        name: "Old",
        topic: null,
        coordinatorSessionId: null,
        lastActivityAt: null,
        hasUnread: false,
        closed: true,
      },
    ]);
    expect(asked[0]?.url).toBe("https://api.anthropic.com/v1/code/channels?scope=joined&limit=100");
    expect(asked[0]?.headers.get("authorization")).toBe("Bearer token");
    expect(asked[0]?.headers.get("x-organization-uuid")).toBe("org-1");
  });

  it("reads a page of messages, telling people, Claude and server notices apart", async () => {
    const { client, asked } = clientAnswering(
      200,
      JSON.stringify({
        next_cursor: "17.abc",
        data: [
          {
            id: "cmsg_01abcNOTE",
            thread_root_id: "cmsg_01abcNOTE",
            author_session_id: "cse_1",
            server_notice: true,
            body: JSON.stringify({
              kind: "message_routed",
              text: "Routed to a thread.",
              thread_root_id: THREAD,
            }),
            created_at: "2026-12-11T22:30:00Z",
            reply_count: "0",
          },
          {
            id: THREAD,
            thread_root_id: THREAD,
            author_account_id: "user_1",
            body: "Start the report",
            created_at: "2026-12-11T19:43:42Z",
            reply_count: "6",
            has_thread: true,
            thread_status: "working",
            has_unread: true,
            bound_sessions: [
              {
                id: "cse_2",
                title: "Write the report",
                status_bucket: "working",
                current_step: "Draft",
                steps_completed: "5",
                steps_total: "9",
              },
            ],
            attached_outputs: [
              { id: "f.0", filename: "run.csv", path: "out/run.csv", size_bytes: "53713" },
            ],
          },
        ],
      }),
    );
    const page = await client.timeline({ projectId: PROJECT, cursor: "16.xyz" });
    expect(asked[0]?.url).toBe(
      `https://api.anthropic.com/v1/code/channels/${PROJECT}/timeline?limit=40&cursor=16.xyz`,
    );
    expect(page.nextCursor).toBe("17.abc");
    expect(page.messages[0]).toMatchObject({
      author: "claude",
      body: "",
      notice: {
        kind: "message_routed",
        text: "Routed to a thread.",
        detail: null,
        threadId: THREAD,
      },
      threadStatus: null,
    });
    expect(page.messages[1]).toMatchObject({
      id: THREAD,
      author: "you",
      body: "Start the report",
      notice: null,
      replyCount: 6,
      threadStatus: "working",
      hasUnread: true,
      sessions: [
        {
          id: "cse_2",
          title: "Write the report",
          state: "working",
          currentStep: "Draft",
          stepsCompleted: 5,
          stepsTotal: 9,
        },
      ],
      files: [{ id: "f.0", filename: "run.csv", path: "out/run.csv", sizeBytes: 53713 }],
    });
  });

  it("keeps a notice whose body is not JSON as its text", async () => {
    const { client } = clientAnswering(
      200,
      JSON.stringify({
        data: [{ id: "cmsg_1", server_notice: true, body: "plain", created_at: "2026-12-11" }],
      }),
    );
    const [message] = await client.thread({ projectId: PROJECT, threadId: THREAD });
    expect(message?.notice).toEqual({ kind: null, text: "plain", detail: null, threadId: null });
    expect(message?.threadId).toBe("cmsg_1");
  });

  it("groups threads by status, with the server's count", async () => {
    const { client } = clientAnswering(
      200,
      JSON.stringify({
        sections: [
          { status: "needs_input", count: "0", data: [] },
          {
            status: "resolved",
            count: "39",
            data: [{ id: THREAD, body: "Done", created_at: "2026-10-16", has_thread: true }],
          },
        ],
      }),
    );
    const sections = await client.threads({ projectId: PROJECT });
    expect(
      sections.map((section) => [section.status, section.count, section.threads.length]),
    ).toEqual([
      ["needs_input", 0, 0],
      ["resolved", 39, 1],
    ]);
  });

  it("refuses an id that is not a project's or a thread's before asking the server", async () => {
    const { client, asked } = clientAnswering(200, "{}");
    await expect(client.threads({ projectId: "../sessions" })).rejects.toThrow(
      "That is not a project id.",
    );
    await expect(client.thread({ projectId: PROJECT, threadId: "x/../y" })).rejects.toThrow(
      "That is not a thread id.",
    );
    expect(asked).toEqual([]);
  });

  it("reports the server's reason when it refuses", async () => {
    const refused = clientAnswering(
      400,
      JSON.stringify({ error: { message: "this action is not available" } }),
    );
    await expect(refused.client.list({})).rejects.toThrow(
      "Claude's servers refused the request: this action is not available.",
    );
    const signedOut = clientAnswering(401, "{}");
    await expect(signedOut.client.list({})).rejects.toThrow("sign-in was refused");
    const changed = clientAnswering(200, JSON.stringify({ projects: [] }));
    await expect(changed.client.list({})).rejects.toThrow("a form this viewer cannot read");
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
