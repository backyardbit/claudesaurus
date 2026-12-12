import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { pathToFileURL } from "node:url";
import { build } from "esbuild";

const here = path.dirname(new URL(import.meta.url).pathname);
const root = path.resolve(here, "..", "..", "..", "..");

const bundled = await build({
  stdin: {
    contents: `
      export { createProjectsClient } from "./src/main/projects/api";
      export { MessageSchema, noticeOf } from "./src/main/projects/messages";
      export { eventOf, readFrames, redialDelay } from "./src/main/projects/stream";
      export { parseSignIn } from "./src/main/projects/signIn";
      export { PROJECTS_INPUTS } from "./src/main/projects/inputs";
      export { opensInTerminalBrowser } from "./src/main/projects/links";
    `,
    resolveDir: root,
    loader: "ts",
  },
  bundle: true,
  platform: "node",
  format: "esm",
  write: false,
  logLevel: "warning",
});
const scratch = fs.mkdtempSync(path.join(os.tmpdir(), "projects-cases-"));
const module = path.join(scratch, "projects.mjs");
fs.writeFileSync(module, bundled.outputFiles[0].text);
const {
  createProjectsClient,
  MessageSchema,
  noticeOf,
  eventOf,
  readFrames,
  redialDelay,
  parseSignIn,
  PROJECTS_INPUTS,
  opensInTerminalBrowser,
} = await import(pathToFileURL(module).href);
fs.rmSync(scratch, { recursive: true, force: true });

const PROJECT = "chan_01abc";
const THREAD = "cmsg_01abcROOT";
const REPLY = "cmsg_01abcREPLY";
const PRESS = "press-0123456789abcdef";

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

const trigger = (id, project) => ({
  id,
  name: `Routine ${id}`,
  cron_expression: "0 9 * * 1",
  enabled: true,
  next_run_at: "2026-12-14T09:00:00Z",
  last_fired_at: "2026-12-07T09:00:00Z",
  hearth_channel_id: project,
});

const root1 = (id) => ({ id, created_at: "2026-12-01T00:00:00Z", has_thread: true });
const none = { threadId: null, lastReadMessageId: null, unread: false };

const fullMessage = {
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
    { id: "cmsg_01abcOUT.0", filename: "run.csv", path: "out/run.csv", size_bytes: "53713" },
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
};

const many = (count, make) => Array.from({ length: count }, (_, index) => make(index + 1));

const apiCases = [
  {
    name: "lists projects with the sign-in's token and organization",
    method: "list",
    input: {},
    answers: [
      {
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
            {
              id: "chan_03",
              name: "Odd",
              topic: 7,
              icon: "Beaker",
              color: "aqua",
              overview_session_id: "cse_9",
              membership: "none",
              last_message_at: "2026-12-01T00:00:00Z",
              has_unread: "yes",
              needs_attention_thread_count: [3],
              disabled_at: "2026-12-02T00:00:00Z",
            },
          ],
        },
      },
    ],
  },
  {
    name: "a list with a project that has no name cannot be read",
    method: "list",
    input: {},
    answers: [{ body: { data: [{ id: PROJECT }] } }],
  },
  {
    name: "reads a page of the timeline and maps every field of a message",
    method: "timeline",
    input: { projectId: PROJECT, cursor: "16.xyz" },
    answers: [
      {
        body: {
          next_cursor: "17.abc",
          data: [
            fullMessage,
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
      },
    ],
  },
  {
    name: "reads the newest page of the timeline without a cursor",
    method: "timeline",
    input: { projectId: PROJECT, cursor: null },
    answers: [{ body: { data: [] } }],
  },
  {
    name: "a cursor is written into the address as a form would write it",
    method: "timeline",
    input: { projectId: PROJECT, cursor: "a b&c=d/é*~'()!" },
    answers: [{ body: { data: [], next_cursor: "" } }],
  },
  {
    name: "gathers thread roots across pages until the server has no more",
    method: "threadRoots",
    input: { projectId: PROJECT },
    answers: [
      { body: { data: [root1("cmsg_1")], next_cursor: "p2" } },
      { body: { data: [root1("cmsg_2")] } },
    ],
  },
  {
    name: "stops after five pages of thread roots and says the list is cut",
    method: "threadRoots",
    input: { projectId: PROJECT },
    answers: many(6, (page) => ({
      body: {
        data: [{ id: `cmsg_${page}`, created_at: "2026-12-01T00:00:00Z" }],
        next_cursor: `p${page + 1}`,
      },
    })),
  },
  {
    name: "stops gathering thread roots when the cursor does not move",
    method: "threadRoots",
    input: { projectId: PROJECT },
    answers: [
      { body: { data: [root1("cmsg_1")], next_cursor: "same" } },
      { body: { data: [root1("cmsg_2")], next_cursor: "same" } },
      { body: { data: [root1("cmsg_3")], next_cursor: "same" } },
    ],
  },
  {
    name: "reads one thread, oldest first as the server sends it",
    method: "thread",
    input: { projectId: PROJECT, threadId: THREAD },
    answers: [
      {
        body: {
          data: [
            { id: THREAD, created_at: "2026-12-11T10:00:00Z" },
            { id: REPLY, thread_root_id: THREAD, created_at: "2026-12-11T10:01:00Z" },
          ],
        },
      },
    ],
  },
  {
    name: "reads the decision's state from the message that carries it",
    method: "thread",
    input: { projectId: PROJECT, threadId: THREAD },
    answers: [
      {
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
      },
    ],
  },
  {
    name: "lists pull requests",
    method: "pullRequests",
    input: { projectId: PROJECT },
    answers: [
      {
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
            { url: "https://github.com/acme/site/pull/13", number: "13" },
            { url: "https://github.com/acme/site/pull/0", number: null, additions: "x" },
            null,
          ],
        },
      },
    ],
  },
  {
    name: "pull requests that are not a list are none",
    method: "pullRequests",
    input: { projectId: PROJECT },
    answers: [{ body: { data: "soon" } }],
  },
  {
    name: "lists artifacts",
    method: "artifacts",
    input: { projectId: PROJECT },
    answers: [
      {
        body: {
          data: [
            {
              slug: "a1b2",
              title: "Footer design",
              url: "https://claude.ai/artifact/a1b2",
              updated_at: "2026-12-09T08:00:00Z",
              thread_ids: [THREAD],
            },
            { slug: "c3", url: "https://claude.ai/artifact/c3", thread_ids: [THREAD, 5, null] },
            { title: "No slug" },
          ],
        },
      },
    ],
  },
  {
    name: "lists every file, following the cursor until it comes back empty",
    method: "files",
    input: { projectId: PROJECT },
    answers: [
      {
        body: {
          entries: [{ path: "out", is_directory: true, size_bytes: "0", created_at: "2026-12-01" }],
          cursor: "next",
        },
      },
      { body: { entries: [{ path: "out/run.csv", size_bytes: "502" }], cursor: "" } },
    ],
  },
  {
    name: "stops after four pages of files and says the listing is cut",
    method: "files",
    input: { projectId: PROJECT },
    answers: many(5, (page) => ({ body: { entries: [{ path: `f${page}` }], cursor: `c${page}` } })),
  },
  {
    name: "opens a file as text",
    method: "openFile",
    input: { projectId: PROJECT, path: "out/run.csv" },
    answers: [
      { body: { type: "text", content: "a,b\n1,2\n", filename: "run.csv", size_bytes: "8" } },
    ],
  },
  {
    name: "does not open a file that is not text",
    method: "openFile",
    input: { projectId: PROJECT, path: "out/photo.png" },
    answers: [{ body: { type: "download", data: "AAAA" } }],
  },
  {
    name: "opens a thread's output by its id",
    method: "openOutput",
    input: { projectId: PROJECT, outputId: "cmsg_01abcOUT.3" },
    answers: [{ body: { type: "text", content: "done", filename: "summary.md" } }],
  },
  {
    name: "names an output it cannot show by its id",
    method: "openOutput",
    input: { projectId: PROJECT, outputId: "cmsg_01abcOUT.3" },
    answers: [{ body: { type: "unsupported", reason: "too_large" } }],
  },
  {
    name: "joins the project's own routines with the account's triggers that name it",
    method: "routines",
    input: { projectId: PROJECT },
    answers: [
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
    ],
  },
  {
    name: "keeps the routines one source gave when the other is refused",
    method: "routines",
    input: { projectId: PROJECT },
    answers: [
      { body: { routines: [{ id: "trig_1", name: "Digest", enabled: false }] } },
      { status: 400, body: { error: { message: "beta not enabled" } } },
    ],
  },
  {
    name: "fails when neither source of routines answers",
    method: "routines",
    input: { projectId: PROJECT },
    answers: [{ status: 500, body: { error: { message: "down" } } }],
  },
  {
    name: "reads the project's settings",
    method: "settings",
    input: { projectId: PROJECT },
    answers: [
      {
        body: {
          config: {
            system_prompt_addendum: "Write plainly.",
            default_model: "claude-opus-5-5",
            default_source_urls: ["https://github.com/acme/site"],
            memory_enabled: true,
          },
        },
      },
    ],
  },
  {
    name: "settings without a config cannot be read",
    method: "settings",
    input: { projectId: PROJECT },
    answers: [{ body: {} }],
  },
  {
    name: "sends a message to the project chat",
    method: "send",
    input: { projectId: PROJECT, threadId: null, body: "Hello", clientMessageId: "c-1" },
    answers: [
      {
        body: {
          message_id: REPLY,
          thread_root_id: THREAD,
          created_at: "2026-12-11T23:00:00Z",
          delivery_blocked_reason: "proof_too_weak",
        },
      },
    ],
  },
  {
    name: "sends a reply into a thread",
    method: "send",
    input: { projectId: PROJECT, threadId: THREAD, body: "More <b> & é", clientMessageId: "c-2" },
    answers: [{ body: { message_id: REPLY } }],
  },
  {
    name: "does not send again by itself when a send fails",
    method: "send",
    input: { projectId: PROJECT, threadId: null, body: "Hi", clientMessageId: "c" },
    answers: [
      {
        status: 429,
        body: {
          error: { message: "You're sending messages too quickly.", reason: "rate_limited" },
        },
      },
    ],
  },
  {
    name: "does not send again by itself when a send comes back without an id",
    method: "send",
    input: { projectId: PROJECT, threadId: null, body: "Hi", clientMessageId: "c" },
    answers: [{}],
  },
  {
    name: "answers a decision with an option",
    method: "choose",
    input: { projectId: PROJECT, decisionId: THREAD, choice: { optionIndex: 1 } },
    answers: [{ body: { already_decided: true, option_index: 1 } }],
  },
  {
    name: "answers a decision with a skip",
    method: "choose",
    input: { projectId: PROJECT, decisionId: THREAD, choice: { skip: true } },
    answers: [{}],
  },
  {
    name: "presses a card's button, taking an empty answer as success",
    method: "press",
    input: { projectId: PROJECT, messageId: REPLY, actionId: "approve", pressId: PRESS },
    answers: [{}],
  },
  {
    name: "resolves a thread with only the field given",
    method: "updateThread",
    input: { projectId: PROJECT, threadId: THREAD, resolved: true },
    answers: [
      {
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
      },
    ],
  },
  {
    name: "renames a thread with only the field given",
    method: "updateThread",
    input: { projectId: PROJECT, threadId: THREAD, displayName: "Footer" },
    answers: [{ body: { message: { id: THREAD, created_at: "2026-12-11T10:00:00Z" } } }],
  },
  {
    name: "reopens and renames a thread at once",
    method: "updateThread",
    input: { projectId: PROJECT, threadId: THREAD, resolved: false, displayName: "F" },
    answers: [{ body: { message: { id: THREAD, created_at: "2026-12-11T10:00:00Z" } } }],
  },
  {
    name: "reads the thread again when an update answers with nothing",
    method: "updateThread",
    input: { projectId: PROJECT, threadId: THREAD, resolved: true },
    answers: [
      {},
      { body: { data: [{ id: THREAD, created_at: "2026-12-11T10:00:00Z", has_thread: true }] } },
    ],
  },
  {
    name: "says so when an updated thread does not come back",
    method: "updateThread",
    input: { projectId: PROJECT, threadId: THREAD, resolved: true },
    answers: [{ body: { message: "later" } }, { body: { data: [] } }],
  },
  {
    name: "marks the chat read",
    method: "markRead",
    input: { projectId: PROJECT, ...none },
    answers: [{ body: { read_state: { last_read_at: "now" } } }],
  },
  {
    name: "marks a thread read",
    method: "markRead",
    input: { projectId: PROJECT, ...none, threadId: THREAD },
    answers: [{}],
  },
  {
    name: "rewinds to mark a thread unread",
    method: "markRead",
    input: { projectId: PROJECT, ...none, lastReadMessageId: REPLY, unread: true },
    answers: [{}],
  },
  ...[
    ["threadRoots", { projectId: "../sessions" }],
    ["thread", { projectId: PROJECT, threadId: "x/../y" }],
    ["send", { projectId: PROJECT, threadId: "chan_1", body: "Hi", clientMessageId: "c" }],
    ["choose", { projectId: PROJECT, decisionId: "1/choose?x", choice: { skip: true } }],
    ["press", { projectId: PROJECT, messageId: REPLY, actionId: "a/b", pressId: PRESS }],
    ["press", { projectId: PROJECT, messageId: REPLY, actionId: "approve", pressId: "short" }],
    ["press", { projectId: PROJECT, messageId: "chan_1", actionId: "approve", pressId: PRESS }],
    ["markRead", { projectId: PROJECT, ...none, lastReadMessageId: "nope" }],
    ["markRead", { projectId: PROJECT, ...none, threadId: "nope" }],
    ["updateThread", { projectId: PROJECT, threadId: `${THREAD}\n`, resolved: true }],
    ...[THREAD, "cmsg_01abcOUT.x", "cmsg_01abcOUT.0/media", "file.0"].map((outputId) => [
      "openOutput",
      { projectId: PROJECT, outputId },
    ]),
    ...["", "/etc/passwd", "../other", "out/../../other", "out\\..\\x"].map((file) => [
      "openFile",
      { projectId: PROJECT, path: file },
    ]),
  ].map(([method, input]) => ({
    name: `refuses ${method} ${JSON.stringify(input)} before asking the server`,
    method,
    input,
    answers: [{ body: {} }],
  })),
  {
    name: "reports the server's message when it refuses",
    method: "list",
    input: {},
    answers: [{ status: 400, body: { error: { message: "this action is not available" } } }],
  },
  {
    name: "reports the server's reason when it gives no message",
    method: "list",
    input: {},
    answers: [{ status: 409, body: { error: { reason: "decision_revised" } } }],
  },
  {
    name: "reports the status when the server says nothing",
    method: "list",
    input: {},
    answers: [{ status: 502 }],
  },
  {
    name: "reports the status when the server's refusal is not JSON",
    method: "list",
    input: {},
    answers: [{ status: 503, raw: "<html>busy</html>" }],
  },
  {
    name: "says the sign-in was refused",
    method: "list",
    input: {},
    answers: [{ status: 401, body: {} }],
  },
  {
    name: "says so when the answer has changed its form",
    method: "list",
    input: {},
    answers: [{ body: { projects: [] } }],
  },
  {
    name: "says so when the answer is not JSON",
    method: "list",
    input: {},
    answers: [{ raw: "not json" }],
  },
  {
    name: "drops a full stop from the server's reason before adding its own",
    method: "settings",
    input: { projectId: PROJECT },
    answers: [{ status: 403, body: { error: { message: "Not a member." } } }],
  },
];

const apiLines = [];
for (const test of apiCases) {
  const requests = [];
  const client = createProjectsClient({
    signIn: async () => ({ accessToken: "token", organizationId: "org-1" }),
    fetch: async (url, init) => {
      const headers = new Headers(init?.headers);
      const index = Math.min(requests.length + 1, test.answers.length) - 1;
      requests.push({
        url: String(url),
        method: init?.method ?? "GET",
        authorization: headers.get("authorization"),
        organization: headers.get("x-organization-uuid"),
        version: headers.get("anthropic-version"),
        beta: headers.get("anthropic-beta"),
        contentType: headers.get("content-type"),
        body: init?.body ? JSON.parse(String(init.body)) : null,
        answer: index,
      });
      const answer = test.answers[index] ?? {};
      const text = answer.raw ?? (answer.body === undefined ? "" : JSON.stringify(answer.body));
      return new Response(text, { status: answer.status ?? 200 });
    },
  });
  const line = { ...test, asked: requests };
  const checked = PROJECTS_INPUTS[test.method].safeParse(test.input);
  if (!checked.success) throw new Error(`${test.name}: the input is not one ${test.method} takes`);
  try {
    line.result = await client[test.method](checked.data);
  } catch (error) {
    line.error = error.message;
  }
  apiLines.push(line);
}

const rawNotice = (body, state = {}) => ({ body, decision: null, card: null, ...state });
const notice = (fields, state = {}) => rawNotice(JSON.stringify(fields), state);
const decided = (state) => ({
  decision: { type: null, reason: null, option_index: null, ...state },
});

const noticeCases = [
  notice({
    kind: "status",
    text: "Checking the footer\n\n✓ Read the page\n✔️ Found the bug\n✅ Wrote a fix\n✱ Running tests\n○ Open a pull request\n◯ Ask for review\n• Merge\nLoose line",
  }),
  notice({ kind: "status", text: "  Only a title  " }),
  notice({ kind: "status" }),
  notice({ kind: "status", text: "T\n   \n  ✓   spaced  \n✓\n✔️\n🙂 other" }),
  notice(asked),
  notice(asked, decided({ type: "closed", reason: "withdrawn" })),
  notice(asked, decided({ type: "closed" })),
  notice(asked, decided({ type: "chosen", option_index: 1 })),
  notice(asked, decided({ type: "chosen", option_index: 9 })),
  notice(asked, decided({ type: "chosen", option_index: "0" })),
  notice(asked, decided({ type: "chosen", option_index: 0.5 })),
  notice(asked, decided({ type: "chosen", option_index: -1 })),
  notice(asked, decided({ type: "chosen" })),
  notice(asked, decided({ type: "skipped" })),
  notice(asked, decided({ type: "open" })),
  notice(asked, decided({})),
  notice({ ...asked, decision: { question: "No options" } }),
  notice({ ...asked, decision: { question: "", options: [{ label: "A" }] } }),
  notice({ ...asked, decision: { question: "Q", options: [] } }),
  notice({ ...asked, decision: { question: "Q", options: [{ label: "A" }, { label: 5 }] } }),
  notice({ ...asked, decision: { question: "Q", options: [{ label: "A" }], recommended: 1.5 } }),
  notice({ ...asked, decision: { question: "Q", options: [{ label: "A" }], recommended: "0" } }),
  notice({ ...asked, text: "", decision: null }),
  ...["decide", "resolve_project_proposal", "resolve_project_setup"].map((tool) =>
    notice({ kind: "activity", tool, text: "Closed a card" }),
  ),
  ...["attached_outputs_updated", "recap", "thread_progress", "browser_window", "queued"].map(
    (kind) => notice({ kind, text: "Not for people" }),
  ),
  notice({ kind: "thread_started", text: "Created a thread.", retracted: true }),
  notice({ kind: "thread_started", text: "Created a thread.", retracted: "true" }),
  notice({ kind: "suggested_replies", text: "" }),
  notice({
    kind: "activity",
    tool: "send_message",
    text: "From coordinator",
    content: "Please also update the header.",
    thread_root_id: THREAD,
  }),
  notice({
    kind: "activity",
    text: "Did something",
    link_thread_id: REPLY,
    thread_root_id: THREAD,
  }),
  notice({ kind: "activity", tool: 7, text: { type: "link", text: "a", url: "https://x" } }),
  notice({
    kind: "message_routed",
    text: "Routed to a thread.",
    thread_root_id: THREAD,
    message_ids: [REPLY],
  }),
  notice({ kind: "message_routed", message_ids: [REPLY, 4, null, ""] }),
  notice({ kind: "thread_started", text: "Created a thread.", thread_root_id: THREAD }),
  notice({ kind: "error", text: "Thread couldn't start", code: "start_failed" }),
  notice({ kind: "error" }),
  notice({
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
  }),
  notice(
    { kind: "widget", family: "blocks", text: "", input: { blocks: [{ type: "divider" }] } },
    { card: { open: true, answers_decision_thread_root_id: THREAD } },
  ),
  notice(
    { kind: "widget", family: "blocks", text: "t", input: { blocks: [{ type: "divider" }] } },
    { card: { open: null } },
  ),
  notice({
    kind: "widget",
    family: "blocks",
    text: "Odd blocks",
    input: {
      blocks: [
        null,
        "header",
        { text: "no type" },
        { type: "header" },
        { type: "header", accessory: { type: "badge", text: "Only a badge" } },
        { type: "header", text: "H", accessory: { type: "badge" } },
        { type: "header", text: "H2", accessory: { type: "button", label: "No id" } },
        { type: "section", label: "Only a label" },
        { type: "section", accessory: { type: "button", id: "go" } },
        { type: "context" },
        { type: "context", text: "c", accessory: { type: "button", id: "ignored" } },
        { type: "fields", fields: [] },
        { type: "fields", columns: [{ value: "wrong key" }] },
        {
          type: "fields",
          fields: ["x", null, {}, { label: 5, value: { type: "time", at: "" }, tone: "" }],
        },
        { type: "table", headers: [], rows: [] },
        {
          type: "table",
          headers: ["A", 5, null, { type: "link", text: "l", url: "u" }],
          rows: "none",
        },
        { type: "table", rows: [["a", null, 2], "row", null, []] },
        { type: "progress", value: "3", max: "x" },
        { type: "progress", value: "3", max: "10", label: "" },
        { type: "progress", value: null, max: 5 },
        { type: "actions", elements: [] },
        {
          type: "actions",
          elements: [
            { type: "button", id: "", label: "Empty id" },
            { type: "button", id: "ok" },
          ],
        },
      ],
    },
  }),
  notice({
    kind: "widget",
    family: "blocks",
    text: "A flight",
    input: { blocks: [{ type: "route" }] },
  }),
  notice({ kind: "widget", family: "visualize", text: "A chart" }),
  notice({ kind: "widget", family: "blocks", text: "No input", input: "none" }),
  notice({ kind: "thread_session", text: "Laptop joined" }),
  rawNotice("plain"),
  rawNotice('["not", "a notice"]'),
  rawNotice("{}"),
  rawNotice('{"kind": 5, "text": "x"}'),
  rawNotice("null"),
  rawNotice(""),
];

const noticeLines = noticeCases.map((test) => ({
  ...test,
  notice: noticeOf(test.body, { decision: test.decision, card: test.card }),
}));

const messageCases = [
  fullMessage,
  {
    id: REPLY,
    thread_root_id: THREAD,
    author_session_id: "cse_2",
    body: "On it",
    created_at: "2026-12-11T19:44:00Z",
    thread_status: "idle",
  },
  { id: "cmsg_1", created_at: "2026-12-11" },
  { id: "cmsg_1" },
  { created_at: "2026-12-11" },
  { id: 5, created_at: "2026-12-11" },
  "message",
  null,
  [],
  {
    id: "cmsg_2",
    created_at: "2026-12-11",
    thread_root_id: "",
    body: 5,
    server_notice: "true",
    in_timeline: "true",
    has_thread: 1,
    reply_count: "",
    thread_status: "working",
    has_unread: null,
    bound_sessions: "none",
    attachments: [null, "x", { file_id: "", id: "f", filename: "a" }, { id: "g", filename: 5 }],
    reactions: [
      { glyph: "", emoji: "", count: 1 },
      { emoji: "x", count: "many", viewer_reacted: "yes" },
    ],
  },
  {
    id: "cmsg_3",
    created_at: "2026-12-11",
    has_thread: true,
    thread_status: "sleeping",
    reply_count: 2.5,
    start_failure_code: "",
    in_timeline: false,
    attached_outputs: [{ id: "o", filename: "f", size_bytes: true }, { id: "o2" }],
    bound_sessions: [{ id: "s", steps_completed: [4], steps_total: {} }],
  },
  {
    id: "cmsg_state",
    created_at: "2026-12-11",
    server_notice: true,
    body: JSON.stringify(asked),
    decision_state: "chosen",
    card_state: [],
  },
  {
    id: "cmsg_state_2",
    created_at: "2026-12-11",
    server_notice: true,
    body: JSON.stringify(asked),
    decision_state: { type: 5, reason: "", option_index: "1" },
  },
  {
    id: "cmsg_4",
    created_at: "2026-12-11",
    has_thread: true,
    thread_status: "needs_input",
    reply_count: " 12 ",
    server_notice: true,
    body: "not json",
  },
  ...["0x10", "1e3", "-4", "abc", "Infinity", "12px", false, [], ["7"], [1, 2], {}].map(
    (count, index) => ({
      id: `cmsg_count_${index}`,
      created_at: "2026-12-11",
      reply_count: count,
    }),
  ),
];

const messageLines = messageCases.map((raw) => {
  const parsed = MessageSchema.safeParse(raw);
  return { raw, message: parsed.success ? parsed.data : null };
});

const frameCases = [
  [
    "",
    ':keepalive\n\nid: 41\nevent: session_activity\ndata: {"working":true}\n\nevent:caught_up\ndata:{}\n\n',
  ],
  ["", "data: one\ndata: two\n\n"],
  ["", "id: 5\r\nevent: thread_deleted\r\ndata: {}\r\n\r\n"],
  ["", "event: a\rdata: 1\r\revent: b\rdata: 2\r\r"],
  ["event: a\ndata", ": 1\n\n"],
  ["", "id\nevent\ndata\n\n"],
  ["", "data:  two spaces\nid:\nretry: 500\nother\n\n"],
  ["", "\n\n\n\n"],
  ["", "event: unfinished\ndata: 1"],
  ["", ""],
  ["x\r", "\ny"],
  ["data: é", "\n\n"],
];
const whole = 'id: 9\nevent: channel_message\ndata: {"id":"cmsg_1"}\n\n';
for (let cut = 1; cut < whole.length; cut++)
  frameCases.push(
    ["", whole.slice(0, cut)],
    [readFrames("", whole.slice(0, cut)).pending, whole.slice(cut)],
  );
const crlf = "event: a\r\ndata: 1\r\n\r\nevent: b\r\ndata: 2\r\n\r\n";
for (let cut = 1; cut < crlf.length; cut++)
  frameCases.push(
    ["", crlf.slice(0, cut)],
    [readFrames("", crlf.slice(0, cut)).pending, crlf.slice(cut)],
  );

const frameLines = frameCases.map(([before, chunk]) => {
  const read = readFrames(before, chunk);
  return { before, chunk, frames: read.frames, rest: read.pending };
});

const rawFrame = (event, data, id = null) => ({ id, event, data });
const frame = (event, fields, id = null) => rawFrame(event, JSON.stringify(fields), id);
const working = { session_id: "cse_1", thread_root_id: THREAD, working: true, at: "now" };
const eventCases = [
  frame("channel_message", {
    id: "cmsg_01abcNEW",
    thread_root_id: THREAD,
    author_account_id: "user_1",
    body: "Hello",
    created_at: "2026-12-11T23:00:00Z",
  }),
  frame("channel_message", { body: "no id" }),
  frame("private_channel_message", { id: "cmsg_p", created_at: "2026-12-11" }),
  rawFrame("channel_message", "not json"),
  frame("channel_message_updated", { id: "cmsg_2", thread_root_id: THREAD }),
  frame("channel_message_updated", { id: "cmsg_2" }),
  frame("channel_message_reactions", { message_id: "cmsg_2", reactions: [] }),
  ...["channel_message_deleted", "thread_deleted", "thread_resolved", "thread_session_bound"].map(
    (name) => frame(name, { thread_root_id: THREAD }),
  ),
  rawFrame("thread_deleted", "not json"),
  rawFrame("thread_deleted", "[]"),
  frame("private_thread_resolved", { thread_root_id: 5 }),
  frame("session_activity", working),
  frame("private_session_activity", { ...working, thread_root_id: null, working: false }),
  frame("session_activity", { working: true }),
  frame("session_activity", { session_id: "", working: true }),
  frame("session_activity", { session_id: "cse_2", working: "yes" }),
  frame("private_private_session_activity", working),
  ...["caught_up", "session_partial_reply", "member_presence", "stream_closing", "message"].map(
    (name) => frame(name, { thread_root_id: THREAD, session_id: "cse_1" }),
  ),
];
const eventLines = eventCases.map((read) => ({ frame: read, event: eventOf(PROJECT, read) }));

const inputCases = [
  ["list", {}],
  ["list", { extra: 1 }],
  ["list", null],
  ["list", []],
  ["timeline", { projectId: PROJECT }],
  ["timeline", { projectId: PROJECT, cursor: null }],
  ["timeline", { projectId: PROJECT, cursor: "c" }],
  ["timeline", { projectId: 5, cursor: null }],
  ["timeline", { cursor: null }],
  ["threadRoots", { projectId: PROJECT }],
  ["thread", { projectId: PROJECT }],
  ["thread", { projectId: PROJECT, threadId: THREAD }],
  ["openFile", { projectId: PROJECT, path: "" }],
  ["openFile", { projectId: PROJECT }],
  ["openOutput", { projectId: PROJECT, outputId: 5 }],
  ["send", { projectId: PROJECT, threadId: null, body: 7 }],
  ["send", { projectId: PROJECT, threadId: null, body: "", clientMessageId: "c" }],
  ["send", { projectId: PROJECT, threadId: null, body: "b", clientMessageId: "" }],
  ["send", { projectId: PROJECT, threadId: null, body: "b", clientMessageId: "c".repeat(128) }],
  ["send", { projectId: PROJECT, threadId: null, body: "b", clientMessageId: "c".repeat(129) }],
  ["send", { projectId: PROJECT, body: "b", clientMessageId: "c" }],
  ["send", { projectId: PROJECT, threadId: THREAD, body: "b", clientMessageId: "c" }],
  ...[
    { optionIndex: 0 },
    { optionIndex: -1 },
    { optionIndex: 1.5 },
    { optionIndex: "1" },
    { skip: false },
    { skip: true },
    { optionIndex: 2, skip: true },
    { optionIndex: -1, skip: true },
    {},
    null,
    "skip",
  ].map((choice) => ["choose", { projectId: PROJECT, decisionId: THREAD, choice }]),
  ["choose", { projectId: PROJECT, decisionId: THREAD }],
  ["press", { projectId: PROJECT, messageId: REPLY, actionId: "a", pressId: PRESS }],
  ["press", { projectId: PROJECT, messageId: REPLY, actionId: "a" }],
  ["updateThread", { projectId: PROJECT, threadId: THREAD }],
  ["updateThread", { projectId: PROJECT, threadId: THREAD, resolved: "yes" }],
  ["updateThread", { projectId: PROJECT, threadId: THREAD, resolved: null }],
  ["updateThread", { projectId: PROJECT, threadId: THREAD, displayName: "" }],
  ["updateThread", { projectId: PROJECT, threadId: THREAD, displayName: "n".repeat(200) }],
  ["updateThread", { projectId: PROJECT, threadId: THREAD, displayName: "n".repeat(201) }],
  ["updateThread", { projectId: PROJECT, threadId: THREAD, displayName: null }],
  ["markRead", { projectId: PROJECT, threadId: null, lastReadMessageId: null, unread: false }],
  ["markRead", { projectId: PROJECT, threadId: null, lastReadMessageId: null }],
  ["markRead", { projectId: PROJECT, threadId: null, unread: true }],
  ["markRead", { projectId: PROJECT, lastReadMessageId: null, unread: true }],
  ["markRead", { projectId: PROJECT, threadId: null, lastReadMessageId: null, unread: "no" }],
];
const inputLines = inputCases.map(([method, input]) => ({
  method,
  input,
  ok: PROJECTS_INPUTS[method].safeParse(input).success,
}));

const account = JSON.stringify({ oauthAccount: { organizationUuid: "org-1" } });
const credentials = (expiresAt) =>
  JSON.stringify({ claudeAiOauth: { accessToken: "token", expiresAt } });
const signInCases = [
  [credentials(2000), account, 1000],
  ["", account, 1000],
  [credentials(1000), account, 1000],
  [credentials(999), account, 1000],
  [credentials(2000), "{}", 1000],
  [credentials(2000), "", 1000],
  [credentials(2000), JSON.stringify({ oauthAccount: { organizationUuid: "" } }), 1000],
  [JSON.stringify({ claudeAiOauth: { accessToken: "token" } }), account, 1000],
  [JSON.stringify({ claudeAiOauth: { accessToken: "" } }), account, 1000],
  [JSON.stringify({ claudeAiOauth: { accessToken: "token", expiresAt: "soon" } }), account, 1000],
  [JSON.stringify({ claudeAiOauth: { accessToken: "token", expiresAt: null } }), account, 1000],
  ["not json", account, 1000],
];
const signInLines = signInCases.map(([stored, file, now]) => {
  try {
    return { credentials: stored, account: file, now, signIn: parseSignIn(stored, file, now) };
  } catch (error) {
    return { credentials: stored, account: file, now, error: error.message };
  }
});

const delayLines = [
  [0, 0],
  [0, 1],
  [2, 0.5],
  [10, 0],
  [10, 1],
  [1, 0.25],
  [4, 1],
  [3, 0],
].map(([attempt, random]) => ({ attempt, random, delay: redialDelay(attempt, random) }));

const linkLines = [
  "https://claude.ai/code/artifact/455cfdf0",
  "https://claude.ai/artifact/MAgtWWKVtcRc",
  "https://www.claude.ai/x",
  "https://CLAUDE.AI/x",
  "https://claude.ai:8443/x",
  "https://user@claude.ai/x",
  "https://github.com/owner/repo/pull/4",
  "http://claude.ai/code/artifact/1",
  "https://claude.ai.example.com/x",
  "not a url",
  "https:claude.ai/x",
  "",
].map((url) => ({ url, opens: opensInTerminalBrowser(url) }));

const write = (name, lines) =>
  fs.writeFileSync(
    path.join(here, name),
    `${lines.map((line) => JSON.stringify(line)).join("\n")}\n`,
  );
write("api.jsonl", apiLines);
write("notices.jsonl", noticeLines);
write("messages.jsonl", messageLines);
write("frames.jsonl", frameLines);
write("events.jsonl", eventLines);
write("inputs.jsonl", inputLines);
write("signin.jsonl", signInLines);
write("delays.jsonl", delayLines);
write("links.jsonl", linkLines);
