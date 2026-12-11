import { z } from "zod";
import type { ProjectsApi, ProjectsMethod } from "../../shared/projects";

const project = z.object({ projectId: z.string() });

export const PROJECTS_INPUTS = {
  list: z.object({}).transform(() => ({})),
  timeline: project.extend({ cursor: z.string().nullable() }),
  threadRoots: project,
  thread: project.extend({ threadId: z.string() }),
  pullRequests: project,
  artifacts: project,
  files: project,
  openFile: project.extend({ path: z.string() }),
  openOutput: project.extend({ outputId: z.string() }),
  routines: project,
  settings: project,
  send: project.extend({
    threadId: z.string().nullable(),
    body: z.string().min(1),
    clientMessageId: z.string().min(1).max(128),
  }),
  choose: project.extend({
    decisionId: z.string(),
    choice: z.union([
      z.object({ optionIndex: z.number().int().min(0) }),
      z.object({ skip: z.literal(true) }),
    ]),
  }),
  press: project.extend({ messageId: z.string(), actionId: z.string(), pressId: z.string() }),
  updateThread: project.extend({
    threadId: z.string(),
    resolved: z.boolean().optional(),
    displayName: z.string().min(1).max(200).optional(),
  }),
  markRead: project.extend({
    threadId: z.string().nullable(),
    lastReadMessageId: z.string().nullable(),
    unread: z.boolean(),
  }),
} satisfies {
  [Method in ProjectsMethod]: z.ZodType<Parameters<ProjectsApi[Method]>[0]>;
};
