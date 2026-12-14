import { z } from "zod";
import { PULL_REQUEST_METHODS } from "./pr";

export const PR_FRAME_REQUEST = "claudesaurus:pr:request";
export const PR_FRAME_REPLY = "claudesaurus:pr:reply";
export const PR_FRAME_EVENT = "claudesaurus:pr:event";
export const PR_THEME_EVENT = "claudesaurus:theme";

export const PullRequestRefSchema = z.object({
  repository: z.string(),
  number: z.number().int().positive(),
});

export const PrContextSchema = z.object({
  reference: PullRequestRefSchema,
  openedFromChat: z.boolean(),
});

export const PrHandoffSchema = z.object({
  reference: PullRequestRefSchema,
  prompt: z.string().nullable(),
  checkout: z.enum(["worktree", "local"]).nullable(),
});

export const PullRequestMethodSchema = z.enum(PULL_REQUEST_METHODS);
export const PrTabStateSchema = z.enum(["open", "draft", "merged", "closed"]);
export type PrTabState = z.infer<typeof PrTabStateSchema>;

export const PrFrameRequestSchema = z.discriminatedUnion("op", [
  z.object({
    channel: z.literal(PR_FRAME_REQUEST),
    id: z.number().int(),
    op: z.literal("target"),
  }),
  z.object({
    channel: z.literal(PR_FRAME_REQUEST),
    id: z.number().int(),
    op: z.literal("call"),
    method: PullRequestMethodSchema,
    input: z.record(z.string(), z.any()),
  }),
  z.object({
    channel: z.literal(PR_FRAME_REQUEST),
    id: z.number().int(),
    op: z.literal("handoff"),
    input: PrHandoffSchema,
  }),
  z.object({
    channel: z.literal(PR_FRAME_REQUEST),
    op: z.literal("copy"),
    text: z.string(),
  }),
  z.object({
    channel: z.literal(PR_FRAME_REQUEST),
    op: z.literal("quit"),
  }),
  z.object({
    channel: z.literal(PR_FRAME_REQUEST),
    op: z.literal("state"),
    reference: PullRequestRefSchema,
    state: PrTabStateSchema,
  }),
  z.object({
    channel: z.literal(PR_FRAME_REQUEST),
    op: z.literal("escape"),
  }),
  z.object({
    channel: z.literal(PR_FRAME_REQUEST),
    op: z.literal("toggle"),
  }),
]);

export const PrFrameReplySchema = z.discriminatedUnion("ok", [
  z.object({
    channel: z.literal(PR_FRAME_REPLY),
    id: z.number().int(),
    ok: z.literal(true),
    value: z.any(),
  }),
  z.object({
    channel: z.literal(PR_FRAME_REPLY),
    id: z.number().int(),
    ok: z.literal(false),
    error: z.string(),
  }),
]);

export const PrFrameEventSchema = z.object({
  channel: z.literal(PR_FRAME_EVENT),
  event: z.literal("target"),
  context: PrContextSchema,
});

export const TerminalThemeSchema = z.object({
  background: z.array(z.number()),
  foreground: z.array(z.number()),
  ansi: z.array(z.array(z.number()).nullable()),
  selection: z.array(z.number()).nullable().optional(),
});

export const PrThemeEventSchema = z.object({
  channel: z.literal(PR_THEME_EVENT),
  theme: TerminalThemeSchema,
});
