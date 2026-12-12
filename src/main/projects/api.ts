import { z } from "zod";
import type { ProjectFilePreview, ProjectRoutine, ProjectsApi } from "../../shared/projects";
import { count, flag, listOf, MessageSchema, text } from "./messages";
import type { ClaudeSignIn } from "./signIn";

export const API = "https://api.anthropic.com";
const PAGE = 40;
const ROOTS_PAGE = 200;
const ROOTS_PAGES = 5;
const FILES_PAGE = 500;
const FILES_PAGES = 4;
const PREVIEW_CHARACTERS = 400_000;
const READ_TIMEOUT = 20_000;
const WRITE_TIMEOUT = 30_000;
const PROJECT_ID = /^chan_[A-Za-z0-9_-]{1,120}$/;
const MESSAGE_ID = /^cmsg_[A-Za-z0-9_-]{1,160}$/;
const OUTPUT_ID = /^cmsg_[A-Za-z0-9_-]{1,160}\.\d{1,6}$/;
const ACTION_ID = /^[A-Za-z0-9_-]{1,40}$/;
const PRESS_ID = /^[A-Za-z0-9_-]{16,64}$/;

const ProjectSchema = z
  .object({
    id: z.string(),
    name: z.string(),
    topic: text,
    icon: text,
    color: text,
    channel_session_id: text,
    overview_session_id: text,
    membership: z.object({ account_id: text }).nullable().catch(null),
    last_activity_at: text,
    last_message_at: text,
    has_unread: flag,
    needs_attention_thread_count: count,
    archived_at: text,
    disabled_at: text,
  })
  .transform((project) => ({
    id: project.id,
    name: project.name,
    topic: project.topic,
    icon: project.icon,
    color: project.color,
    coordinatorSessionId: project.channel_session_id ?? project.overview_session_id,
    viewerAccountId: project.membership?.account_id ?? null,
    lastActivityAt: project.last_activity_at ?? project.last_message_at,
    hasUnread: project.has_unread,
    waitingCount: project.needs_attention_thread_count ?? 0,
    closed: project.archived_at !== null || project.disabled_at !== null,
  }));

const PullRequestSchema = z
  .object({
    url: z.string(),
    title: text,
    repo: text,
    number: z.coerce.number(),
    state: text,
    additions: count,
    deletions: count,
    thread_root_id: text,
    updated_at: text,
  })
  .transform((pull) => ({
    url: pull.url,
    title: pull.title ?? `#${pull.number}`,
    repository: pull.repo ?? "",
    number: pull.number,
    state: pull.state ?? "unknown",
    additions: pull.additions,
    deletions: pull.deletions,
    threadId: pull.thread_root_id,
    updatedAt: pull.updated_at,
  }));

const ArtifactSchema = z
  .object({
    slug: z.string(),
    title: text,
    url: z.string(),
    updated_at: text,
    thread_ids: listOf(z.string()),
  })
  .transform((artifact) => ({
    id: artifact.slug,
    title: artifact.title ?? "Untitled",
    url: artifact.url,
    updatedAt: artifact.updated_at,
    threadIds: artifact.thread_ids,
  }));

const FileEntrySchema = z
  .object({ path: z.string(), is_directory: flag, size_bytes: count, created_at: text })
  .transform((entry) => ({
    path: entry.path,
    isDirectory: entry.is_directory,
    sizeBytes: entry.size_bytes,
    createdAt: entry.created_at,
  }));

const RoutineSchema = z
  .object({
    id: z.string().min(1),
    name: z.string().min(1),
    cron_expression: text,
    enabled: flag,
    next_run_at: text,
    last_fired_at: text,
    hearth_channel_id: text,
  })
  .transform((routine) => ({
    projectId: routine.hearth_channel_id,
    routine: {
      id: routine.id,
      name: routine.name,
      schedule: routine.cron_expression ?? "",
      enabled: routine.enabled,
      nextRunAt: routine.next_run_at,
      lastRunAt: routine.last_fired_at,
    } satisfies ProjectRoutine,
  }));

const SettingsSchema = z
  .object({
    config: z.object({
      system_prompt_addendum: text,
      default_model: text,
      default_source_urls: listOf(z.string()),
      memory_enabled: flag,
    }),
  })
  .transform(({ config }) => ({
    instructions: config.system_prompt_addendum,
    model: config.default_model,
    repositories: config.default_source_urls,
    memoryEnabled: config.memory_enabled,
  }));

const ProjectListSchema = z.object({ data: z.array(ProjectSchema) });
const TimelineSchema = z.object({ data: z.array(MessageSchema), next_cursor: text });
const ThreadSchema = z.object({ data: z.array(MessageSchema) });
const PullRequestsSchema = z.object({ data: listOf(PullRequestSchema) });
const ArtifactsSchema = z.object({ data: listOf(ArtifactSchema) });
const FilesSchema = z.object({ entries: listOf(FileEntrySchema), cursor: text });
const TriggersSchema = z.object({ data: listOf(RoutineSchema) });
const ProjectRoutinesSchema = z.object({ routines: listOf(RoutineSchema) });
const PreviewSchema = z.object({
  type: text,
  content: z.string().nullable().catch(null),
  filename: text,
});
const SentSchema = z.object({
  message_id: z.string().min(1),
  thread_root_id: text,
  created_at: text,
  delivery_blocked_reason: text,
});
const ChosenSchema = z.object({ already_decided: flag }).nullable();
const UpdatedThreadSchema = z.object({ message: MessageSchema.nullable().catch(null) }).nullable();
const AnythingSchema = z.any().transform(() => null);
const FailureSchema = z.object({ error: z.object({ message: text, reason: text }) });

export class ProjectsRequestError extends Error {}

export function checkedId(id: string, pattern: RegExp, what: string) {
  if (!pattern.test(id)) throw new ProjectsRequestError(`That is not a ${what} id.`);
  return id;
}

export const projectPath = (projectId: string) =>
  `/v1/code/channels/${checkedId(projectId, PROJECT_ID, "project")}`;

export const signInHeaders = (signIn: ClaudeSignIn) => ({
  Authorization: `Bearer ${signIn.accessToken}`,
  "anthropic-version": "2023-06-01",
  "x-organization-uuid": signIn.organizationId,
});

function checkedPath(path: string) {
  const segments = path.split("/");
  if (path === "" || path.startsWith("/") || path.includes("\\") || segments.includes("..")) {
    throw new ProjectsRequestError("That is not a path inside the project's files.");
  }
  return path;
}

function previewOf(answer: z.infer<typeof PreviewSchema>, fallback: string): ProjectFilePreview {
  const filename = answer.filename ?? fallback;
  if (answer.type !== "text" || answer.content === null) return { filename, kind: "unsupported" };
  return {
    filename,
    kind: "text",
    content: answer.content.slice(0, PREVIEW_CHARACTERS),
    truncated: answer.content.length > PREVIEW_CHARACTERS,
  };
}

type Call = { method?: "POST" | "PATCH"; body?: string; headers?: { "anthropic-beta": string } };

export function createProjectsClient(options: {
  signIn: () => Promise<ClaudeSignIn>;
  fetch?: typeof fetch;
}): ProjectsApi {
  const send = options.fetch ?? fetch;

  async function ask<T>(path: string, schema: z.ZodType<T>, call: Call = {}): Promise<T> {
    const signIn = await options.signIn();
    const headers = new Headers({ ...signInHeaders(signIn), ...call.headers });
    if (call.body !== undefined) headers.set("Content-Type", "application/json");
    const response = await send(`${API}${path}`, {
      method: call.method ?? "GET",
      headers,
      body: call.body,
      signal: AbortSignal.timeout(call.method === undefined ? READ_TIMEOUT : WRITE_TIMEOUT),
    });
    const raw = await response.text().catch(() => "");
    let body = null;
    try {
      body = raw.trim() === "" ? null : JSON.parse(raw);
    } catch {}
    if (!response.ok) {
      const failure = FailureSchema.safeParse(body);
      const reason =
        (failure.success ? (failure.data.error.message ?? failure.data.error.reason) : null) ??
        `status ${response.status}`;
      throw new ProjectsRequestError(
        response.status === 401
          ? "Claude Code's sign-in was refused. Start `claude` once so it renews it, then refresh."
          : `Claude's servers refused the request: ${reason.replace(/\.$/, "")}.`,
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

  const threadPath = (projectId: string, threadId: string) =>
    `${projectPath(projectId)}/threads/${checkedId(threadId, MESSAGE_ID, "thread")}`;

  return {
    async list() {
      const query = new URLSearchParams({
        scope: "joined",
        limit: "100",
        include_needs_attention_thread_count: "true",
      });
      return (await ask(`/v1/code/channels?${query}`, ProjectListSchema)).data;
    },
    async timeline({ projectId, cursor }) {
      const query = new URLSearchParams({ limit: String(PAGE) });
      if (cursor !== null) query.set("cursor", cursor);
      const page = await ask(`${projectPath(projectId)}/timeline?${query}`, TimelineSchema);
      return { messages: page.data, nextCursor: page.next_cursor };
    },
    async threadRoots({ projectId }) {
      const path = `${projectPath(projectId)}/timeline`;
      const threads: z.infer<typeof MessageSchema>[] = [];
      let cursor: string | null = null;
      for (let page = 0; page < ROOTS_PAGES; page++) {
        const query = new URLSearchParams({ limit: String(ROOTS_PAGE), thread_roots_only: "true" });
        if (cursor !== null) query.set("cursor", cursor);
        const answer: z.infer<typeof TimelineSchema> = await ask(
          `${path}?${query}`,
          TimelineSchema,
        );
        threads.push(...answer.data);
        if (answer.next_cursor === cursor) return { threads, truncated: false };
        cursor = answer.next_cursor;
        if (cursor === null) return { threads, truncated: false };
      }
      return { threads, truncated: true };
    },
    async thread({ projectId, threadId }) {
      return (await ask(threadPath(projectId, threadId), ThreadSchema)).data;
    },
    async pullRequests({ projectId }) {
      return (await ask(`${projectPath(projectId)}/pull_requests?limit=50`, PullRequestsSchema))
        .data;
    },
    async artifacts({ projectId }) {
      return (await ask(`${projectPath(projectId)}/artifacts?limit=50`, ArtifactsSchema)).data;
    },
    async files({ projectId }) {
      const path = `${projectPath(projectId)}/files:list`;
      const entries: z.infer<typeof FileEntrySchema>[] = [];
      let cursor: string | undefined;
      for (let page = 0; page < FILES_PAGES; page++) {
        const answer: z.infer<typeof FilesSchema> = await ask(path, FilesSchema, {
          method: "POST",
          body: JSON.stringify({ recursive: true, limit: FILES_PAGE, cursor }),
        });
        entries.push(...answer.entries);
        if (answer.cursor === null || answer.cursor === cursor) {
          return { entries, truncated: false };
        }
        cursor = answer.cursor;
      }
      return { entries, truncated: true };
    },
    async openFile({ projectId, path }) {
      const answer = await ask(`${projectPath(projectId)}/files:open`, PreviewSchema, {
        method: "POST",
        body: JSON.stringify({ path: checkedPath(path) }),
      });
      return previewOf(answer, path.split("/").at(-1) ?? path);
    },
    async openOutput({ projectId, outputId }) {
      const id = checkedId(outputId, OUTPUT_ID, "file");
      const answer = await ask(`${projectPath(projectId)}/attached_outputs/${id}`, PreviewSchema);
      return previewOf(answer, id);
    },
    async routines({ projectId }) {
      const [own, all] = await Promise.allSettled([
        ask(`${projectPath(projectId)}/routines`, ProjectRoutinesSchema),
        ask("/v1/code/triggers?limit=100&exclude_session_bound_one_shots=true", TriggersSchema, {
          headers: { "anthropic-beta": "ccr-triggers-2026-01-30" },
        }),
      ]);
      if (own.status === "rejected" && all.status === "rejected") throw own.reason;
      const routines = new Map<string, ProjectRoutine>();
      for (const { routine } of own.status === "fulfilled" ? own.value.routines : []) {
        routines.set(routine.id, routine);
      }
      for (const trigger of all.status === "fulfilled" ? all.value.data : []) {
        if (trigger.projectId !== projectId || routines.has(trigger.routine.id)) continue;
        routines.set(trigger.routine.id, trigger.routine);
      }
      return [...routines.values()];
    },
    async settings({ projectId }) {
      return ask(`${projectPath(projectId)}/config`, SettingsSchema);
    },
    async send({ projectId, threadId, body, clientMessageId }) {
      const sent = await ask(`${projectPath(projectId)}/messages`, SentSchema, {
        method: "POST",
        body: JSON.stringify({
          body,
          client_message_id: clientMessageId,
          reply_to_message_id:
            threadId === null ? undefined : checkedId(threadId, MESSAGE_ID, "thread"),
        }),
      });
      return {
        messageId: sent.message_id,
        threadId: sent.thread_root_id,
        createdAt: sent.created_at,
        blocked: sent.delivery_blocked_reason,
      };
    },
    async choose({ projectId, decisionId, choice }) {
      const path = `${projectPath(projectId)}/decisions/${checkedId(decisionId, MESSAGE_ID, "decision")}/choose`;
      const answer = await ask(path, ChosenSchema, {
        method: "POST",
        body: JSON.stringify(
          "skip" in choice ? { skip: true } : { option_index: choice.optionIndex },
        ),
      });
      return { alreadyDecided: answer?.already_decided ?? false };
    },
    async press({ projectId, messageId, actionId, pressId }) {
      const message = checkedId(messageId, MESSAGE_ID, "message");
      const action = checkedId(actionId, ACTION_ID, "button");
      return ask(
        `${projectPath(projectId)}/messages/${message}/actions/${action}/press`,
        AnythingSchema,
        {
          method: "POST",
          body: JSON.stringify({
            channel_id: projectId,
            message_id: message,
            action_id: action,
            press_id: checkedId(pressId, PRESS_ID, "press"),
          }),
        },
      );
    },
    async updateThread({ projectId, threadId, resolved, displayName }) {
      const path = threadPath(projectId, threadId);
      const answer = await ask(path, UpdatedThreadSchema, {
        method: "PATCH",
        body: JSON.stringify({ resolved, display_name: displayName }),
      });
      if (answer?.message) return answer.message;
      const root = (await ask(path, ThreadSchema)).data.find((message) => message.id === threadId);
      if (root === undefined) {
        throw new ProjectsRequestError(
          "The thread was updated, but Claude's servers did not send it back. Refresh to see it.",
        );
      }
      return root;
    },
    async markRead({ projectId, threadId, lastReadMessageId, unread }) {
      return ask(`${projectPath(projectId)}/mark_read`, AnythingSchema, {
        method: "POST",
        body: JSON.stringify({
          thread_id: threadId === null ? undefined : checkedId(threadId, MESSAGE_ID, "thread"),
          last_read_message_id:
            lastReadMessageId === null
              ? undefined
              : checkedId(lastReadMessageId, MESSAGE_ID, "message"),
          allow_rewind: unread ? true : undefined,
        }),
      });
    },
  };
}
