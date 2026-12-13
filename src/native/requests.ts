import { z } from "zod";
import type { UiMessage } from "../shared/protocol";

const text = z.string();
const image = z.object({ mimeType: text, data: text });
const answer = z.discriminatedUnion("action", [
  z.object({
    action: z.literal("accept"),
    content: z.record(text, z.union([text, z.boolean(), z.number(), z.array(text)])).optional(),
  }),
  z.object({ action: z.enum(["decline", "cancel"]) }),
]);
export const uiRequest = z.discriminatedUnion("type", [
  z.object({
    type: z.enum([
      "ready",
      "cancel",
      "newSession",
      "listSessions",
      "listAgents",
      "checkConnectors",
      "listProjects",
      "retryAuth",
      "looked",
      "restart",
      "quit",
    ]),
  }),
  z.object({ type: z.enum(["prompt", "steer"]), text, images: z.array(image) }),
  z.object({ type: z.literal("permission"), requestId: text, optionId: text.nullable() }),
  z.object({ type: z.literal("answer"), requestId: text, answer }),
  z.object({ type: z.literal("setConfig"), configId: text, value: z.union([text, z.boolean()]) }),
  z.object({ type: z.literal("resume"), sessionId: text }),
  z.object({ type: z.enum(["updateConnector", "switchAgent"]), agentId: text }),
  z.object({ type: z.literal("openProject"), projectId: text }),
  z.object({ type: z.literal("authenticate"), methodId: text }),
  z.object({ type: z.literal("copy"), text }),
  z.object({ type: z.literal("openLink"), url: text }),
  z.object({ type: z.literal("focusSubagent"), id: text }),
]) satisfies z.ZodType<UiMessage>;
