import { z } from "zod";
import type {
  ProjectMessage,
  ProjectNotice,
  ProjectsApi,
  ProjectThreadSection,
} from "../../shared/projects";
import type { ClaudeSignIn } from "./signIn";

const API = "https://api.anthropic.com";
const PAGE = 40;
const PROJECT_ID = /^chan_[A-Za-z0-9_-]{1,120}$/;
const MESSAGE_ID = /^cmsg_[A-Za-z0-9_-]{1,160}$/;

const text = z
  .string()
  .nullish()
  .transform((value) => value || null)
  .catch(null);
const count = z.coerce
  .number()
  .nullish()
  .transform((value) => value ?? null)
  .catch(null);
const flag = z.boolean().catch(false);
const ThreadStatusSchema = z.enum([
  "needs_input",
  "failed",
  "working",
  "idle",
  "resolved",
  "archived",
]);

const ProjectSchema = z
  .object({
    id: z.string(),
    name: z.string(),
    topic: text,
    channel_session_id: text,
    overview_session_id: text,
    last_activity_at: text,
    last_message_at: text,
    has_unread: flag,
    archived_at: text,
    disabled_at: text,
  })
  .transform((project) => ({
    id: project.id,
    name: project.name,
    topic: project.topic,
    coordinatorSessionId: project.channel_session_id ?? project.overview_session_id,
    lastActivityAt: project.last_activity_at ?? project.last_message_at,
    hasUnread: project.has_unread,
    closed: project.archived_at !== null || project.disabled_at !== null,
  }));

const SessionSchema = z
  .object({
    id: z.string(),
    title: text,
    status_bucket: text,
    current_step: text,
    steps_completed: count,
    steps_total: count,
  })
  .transform((session) => ({
    id: session.id,
    title: session.title ?? "Untitled session",
    state: session.status_bucket,
    currentStep: session.current_step,
    stepsCompleted: session.steps_completed,
    stepsTotal: session.steps_total,
  }));

const FileSchema = z
  .object({ id: z.string(), filename: z.string(), path: text, size_bytes: count })
  .transform((file) => ({
    id: file.id,
    filename: file.filename,
    path: file.path,
    sizeBytes: file.size_bytes,
  }));

const NoticeSchema = z.object({ kind: text, text: text, content: text, thread_root_id: text });

function noticeOf(body: string): ProjectNotice {
  let decoded: z.infer<typeof NoticeSchema> | null = null;
  try {
    decoded = NoticeSchema.parse(JSON.parse(body));
  } catch {}
  if (!decoded) return { kind: null, text: body, detail: null, threadId: null };
  return {
    kind: decoded.kind,
    text: decoded.text ?? decoded.kind ?? "Update",
    detail: decoded.content,
    threadId: decoded.thread_root_id,
  };
}

const MessageSchema = z
  .object({
    id: z.string(),
    thread_root_id: text,
    author_account_id: text,
    author_session_id: text,
    body: z.string().catch(""),
    server_notice: flag,
    created_at: z.string(),
    reply_count: count,
    has_thread: flag,
    thread_status: ThreadStatusSchema.nullable().catch(null),
    has_unread: flag,
    bound_sessions: z.array(SessionSchema).catch([]),
    attached_outputs: z.array(FileSchema).catch([]),
    referenced_thread_ids: z.array(z.string()).catch([]),
  })
  .transform(
    (message): ProjectMessage => ({
      id: message.id,
      threadId: message.thread_root_id ?? message.id,
      author: message.author_account_id ? "you" : "claude",
      sessionId: message.author_session_id,
      body: message.server_notice ? "" : message.body,
      notice: message.server_notice ? noticeOf(message.body) : null,
      createdAt: message.created_at,
      replyCount: message.reply_count ?? 0,
      threadStatus: message.has_thread ? message.thread_status : null,
      hasUnread: message.has_unread,
      sessions: message.bound_sessions,
      files: message.attached_outputs,
      mentionedThreadIds: message.referenced_thread_ids,
    }),
  );

const ProjectListSchema = z.object({ data: z.array(ProjectSchema) });
const TimelineSchema = z.object({ data: z.array(MessageSchema), next_cursor: text });
const ThreadSchema = z.object({ data: z.array(MessageSchema) });
const ThreadSectionsSchema = z.object({
  sections: z.array(
    z.object({ status: ThreadStatusSchema, count: count, data: z.array(MessageSchema) }),
  ),
});
const FailureSchema = z.object({ error: z.object({ message: z.string() }) });

export class ProjectsRequestError extends Error {}

function checkedId(id: string, pattern: RegExp, what: string) {
  if (!pattern.test(id)) throw new ProjectsRequestError(`That is not a ${what} id.`);
  return id;
}

export function createProjectsClient(options: {
  signIn: () => Promise<ClaudeSignIn>;
  fetch?: typeof fetch;
}): ProjectsApi {
  const send = options.fetch ?? fetch;

  async function get<T>(path: string, schema: z.ZodType<T>): Promise<T> {
    const signIn = await options.signIn();
    const response = await send(`${API}${path}`, {
      headers: {
        Authorization: `Bearer ${signIn.accessToken}`,
        "anthropic-version": "2023-06-01",
        "x-organization-uuid": signIn.organizationId,
      },
      signal: AbortSignal.timeout(20_000),
    });
    const body = await response.json().catch(() => null);
    if (!response.ok) {
      const failure = FailureSchema.safeParse(body);
      const reason = failure.success ? failure.data.error.message : `status ${response.status}`;
      throw new ProjectsRequestError(
        response.status === 401
          ? "Claude Code's sign-in was refused. Start `claude` once so it renews it, then refresh."
          : `Claude's servers refused the request: ${reason}.`,
      );
    }
    const parsed = schema.safeParse(body);
    if (!parsed.success) {
      throw new ProjectsRequestError(
        "Claude's servers answered in a form this viewer cannot read.",
      );
    }
    return parsed.data;
  }

  const projectPath = (projectId: string) =>
    `/v1/code/channels/${checkedId(projectId, PROJECT_ID, "project")}`;

  return {
    async list() {
      const query = new URLSearchParams({ scope: "joined", limit: "100" });
      return (await get(`/v1/code/channels?${query}`, ProjectListSchema)).data;
    },
    async timeline({ projectId, cursor }) {
      const query = new URLSearchParams({ limit: String(PAGE) });
      if (cursor !== null) query.set("cursor", cursor);
      const page = await get(`${projectPath(projectId)}/timeline?${query}`, TimelineSchema);
      return { messages: page.data, nextCursor: page.next_cursor };
    },
    async threads({ projectId }) {
      const { sections } = await get(`${projectPath(projectId)}/threads`, ThreadSectionsSchema);
      return sections.map(
        (section): ProjectThreadSection => ({
          status: section.status,
          count: section.count ?? section.data.length,
          threads: section.data,
        }),
      );
    },
    async thread({ projectId, threadId }) {
      const path = `${projectPath(projectId)}/threads/${checkedId(threadId, MESSAGE_ID, "thread")}`;
      return (await get(path, ThreadSchema)).data;
    },
  };
}
