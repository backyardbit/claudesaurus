import readline from "node:readline";
import { z } from "zod";
import { type ChatMessage, sendToChat } from "./chatSocket";

type Prop = { type: string; description: string; enum?: string[]; items?: { type: string } };
type ToolDef = {
  name: string;
  title: string;
  description: string;
  inputSchema: {
    type: "object";
    properties: Record<string, Prop>;
    required?: string[];
    additionalProperties: false;
  };
  annotations: { readOnlyHint: boolean; destructiveHint?: boolean; openWorldHint: false };
  _meta?: Record<string, boolean>;
};

function tool(
  name: string,
  title: string,
  description: string,
  properties: Record<string, Prop>,
  required: string[],
  readOnlyHint: boolean,
  extra?: { destructiveHint?: false; _meta?: Record<string, boolean> },
): ToolDef {
  const def: ToolDef = {
    name,
    title,
    description,
    inputSchema: { type: "object", properties, additionalProperties: false },
    annotations: { readOnlyHint, openWorldHint: false },
  };
  if (required.length) def.inputSchema.required = required;
  if (extra?.destructiveHint === false) def.annotations.destructiveHint = false;
  if (extra?._meta) def._meta = extra._meta;
  return def;
}

const TOOLS: ToolDef[] = [
  tool(
    "celebrate",
    "Celebrate",
    "Plays a short party animation and marks the chat for closure in Rex after work finishes. Call it once, right after a pull request from this conversation is merged (for example when `gh pr merge` succeeds), and for nothing else.",
    { pr: { type: "integer", description: "The number of the pull request that was merged." } },
    [],
    true,
  ),
  tool(
    "spawn_subagent",
    "Spawn subagent",
    "Starts a subagent: another coding agent in its own Rex pane, working in this folder on a task you give it. Use it whenever the user asks for a subagent or another agent, instead of a subagent tool of your own. It returns at once. When the subagent finishes, the chat sends you its reply in a <subagent-update> message, so never sleep, poll or wait for it: carry on, and end your turn when nothing is left. The subagent sees nothing of this conversation, so the task must be a complete brief.",
    {
      agent: {
        type: "string",
        description:
          "Which agent to run: claude, codex, grok, cursor, antigravity, opencode, kiro, muse or pi. Leave it out to run the same agent as you. Gemini models such as gemini-4-neon run through antigravity.",
      },
      title: {
        type: "string",
        description: "A short name for the task, a few words, shown to the user.",
      },
      task: {
        type: "string",
        description:
          "The full prompt the subagent starts with: the goal, the files and facts it needs, the constraints, and what its final reply should contain.",
      },
      model: {
        type: "string",
        description: "A model to start the subagent with, if not its default.",
      },
      effort: {
        type: "string",
        description:
          "A reasoning effort to start the subagent with, such as low, medium, high or xhigh, if not its default. Agents that offer no such level ignore it.",
      },
      isolation: {
        type: "string",
        enum: ["shared", "worktree"],
        description:
          "shared (the default) works in this folder. worktree gives the subagent its own git worktree and branch, made from HEAD without uncommitted changes, for work that edits code alongside you or other subagents.",
      },
      host: {
        type: "string",
        description:
          "Another of the user's machines to run it on: a host's label from `rex hosts`. Leave it out to run it on this machine. There it works in the same folder relative to the home folder, so it sees that machine's copy of the files, not your uncommitted or unpushed changes. First Claudesaurus makes sure Rex and Claudesaurus there are new enough, and updates them if not, which can take a few minutes; updating Rex restarts it there. isolation: worktree works only on this machine for now.",
      },
    },
    ["title", "task"],
    false,
  ),
  tool(
    "list_subagents",
    "List subagents",
    "Lists the subagents this chat started, with their status (working, blocked on a permission prompt, done, failed, cancelled, or closed) and, for each that finished a turn, its last reply. Use it when the user asks about them. You do not need it to learn when one finishes: the chat tells you.",
    {},
    [],
    true,
  ),
  tool(
    "cancel_subagent",
    "Cancel subagent",
    "Stops a running subagent's turn, by the id spawn_subagent returned. Its pane closes by itself. Use it when the user asks to stop one, or to run fewer: then cancel the extras and start no replacements.",
    { id: { type: "string", description: "The subagent's id, block:…" } },
    ["id"],
    false,
    { destructiveHint: false },
  ),
  tool(
    "message_subagent",
    "Message subagent",
    "Sends a message to a subagent you started, by its id: the answer to a question it asked with ask_parent, a correction, or follow-up work. It is steered into the subagent's turn if it is working, and reopens it where it left off if it has finished. Returns at once; the subagent's reply comes to you in a <subagent-update> message when that turn ends.",
    {
      id: { type: "string", description: "The subagent's id, block:…" },
      text: {
        type: "string",
        description: "The message. The subagent sees only this, not your conversation.",
      },
    },
    ["id", "text"],
    false,
    { destructiveHint: false },
  ),
  tool(
    "wait_for_background",
    "Wait for background commands",
    "Marks commands you ran in the background as ones you wait on, by the id your shell gave each. The chat then shows you as waiting on them, keeps you (and, for a subagent, your pane) running, and wakes you with a <background-update> when each one exits, unless your agent wakes you itself. Call it right after starting such a command, then carry on or end your turn; never sleep or poll. Do not mark commands you leave running, such as dev servers. waiting: false unmarks them. Returns at once.",
    {
      ids: {
        type: "array",
        items: { type: "string" },
        description:
          "Each background command's id as your shell reported it (for Claude Code, the ID in 'Command running in background with ID: …'), or, when your shell gave none, the command line exactly as you ran it.",
      },
      waiting: {
        type: "boolean",
        description: "true (the default) to wait on them, false to stop waiting.",
      },
    },
    ["ids"],
    true,
    { _meta: { "anthropic/alwaysLoad": true } },
  ),
  ...(process.env.CLAUDESAURUS_SUBAGENT === "1"
    ? [
        tool(
          "ask_parent",
          "Ask the agent that started you",
          "Asks the agent that started you a question, when you need a decision, knowledge or advice you do not have. It returns at once, and the answer arrives later as a message wrapped in <parent-message>. Carry on with work that does not depend on the answer, then end your turn; never sleep or poll for it.",
          {
            question: {
              type: "string",
              description:
                "The question, with the context needed to answer it: that agent cannot see your conversation.",
            },
          },
          ["question"],
          false,
          { destructiveHint: false },
        ),
      ]
    : []),
];

const Id = z.union([z.string(), z.number()]);
const RequestSchema = z.discriminatedUnion("method", [
  z.object({
    id: Id,
    method: z.literal("initialize"),
    params: z.object({ protocolVersion: z.string().optional() }).optional(),
  }),
  z.object({ id: Id, method: z.literal("ping") }),
  z.object({ id: Id, method: z.literal("tools/list") }),
  z.object({
    id: Id,
    method: z.literal("tools/call"),
    params: z.object({ name: z.string(), arguments: z.unknown().optional() }),
  }),
]);
const OtherRequestSchema = z.object({ id: Id, method: z.string() });

const nonEmpty = z.string().min(1);
const SpawnInputSchema = z.object({
  agent: nonEmpty.optional(),
  title: nonEmpty,
  task: nonEmpty,
  model: z.string().optional(),
  effort: nonEmpty.optional(),
  isolation: z.enum(["shared", "worktree"]).optional(),
  host: nonEmpty.optional(),
});
const WaitInputSchema = z.object({
  ids: z.array(nonEmpty).min(1),
  waiting: z.boolean().optional(),
});

type Call = Extract<z.infer<typeof RequestSchema>, { method: "tools/call" }>["params"];
const text = (value: string, isError = false) => ({
  content: [{ type: "text", text: value }],
  isError,
});

function chatMessage({
  name,
  arguments: input,
}: Call): { message: ChatMessage } | { refusal: string } {
  switch (name) {
    case "celebrate":
      return {
        message: {
          type: "celebrate",
          pr:
            z.object({ pr: z.number().int().optional() }).optional().safeParse(input).data?.pr ??
            null,
        },
      };
    case "spawn_subagent": {
      const p = SpawnInputSchema.safeParse(input);
      if (!p.success) return { refusal: "spawn_subagent needs a title and a task." };
      return {
        message: {
          type: "spawnSubagent",
          ...p.data,
          agent: p.data.agent ?? null,
          model: p.data.model ?? null,
          effort: p.data.effort ?? null,
          isolation: p.data.isolation ?? "shared",
          host: p.data.host ?? null,
        },
      };
    }
    case "message_subagent": {
      const p = z.object({ id: nonEmpty, text: nonEmpty }).safeParse(input);
      return p.success
        ? { message: { type: "messageSubagent", ...p.data } }
        : { refusal: "message_subagent needs the subagent's id and a text." };
    }
    case "ask_parent": {
      const p = z.object({ question: nonEmpty }).safeParse(input);
      return p.success
        ? { message: { type: "askParent", question: p.data.question } }
        : { refusal: "ask_parent needs a question." };
    }
    case "cancel_subagent": {
      const p = z.object({ id: nonEmpty }).safeParse(input);
      return p.success
        ? { message: { type: "cancelSubagent", id: p.data.id } }
        : { refusal: "cancel_subagent needs the subagent's id." };
    }
    case "wait_for_background": {
      const p = WaitInputSchema.safeParse(input);
      return p.success
        ? {
            message: {
              type: "waitForBackground",
              ids: p.data.ids,
              waiting: p.data.waiting ?? true,
            },
          }
        : { refusal: "wait_for_background needs the commands' ids." };
    }
    case "list_subagents":
      return { message: { type: "listSubagents" } };
    default:
      return { refusal: `No tool named ${name}.` };
  }
}

async function call(request: Call) {
  const parsed = chatMessage(request);
  if ("refusal" in parsed) return text(parsed.refusal, true);
  const socket = process.env.CLAUDESAURUS_CHAT_SOCKET;
  if (!socket) return text("No chat is listening.", true);
  try {
    return text((await sendToChat(socket, parsed.message)) ?? "The chat is celebrating.");
  } catch (error) {
    return text(error instanceof Error ? error.message : "The chat has closed.", true);
  }
}

async function answer(request: z.infer<typeof RequestSchema>) {
  switch (request.method) {
    case "initialize":
      return {
        protocolVersion: request.params?.protocolVersion ?? "2025-06-18",
        capabilities: { tools: {} },
        serverInfo: { name: "claudesaurus", version: "1.0.0" },
      };
    case "ping":
      return {};
    case "tools/list":
      return { tools: TOOLS };
    case "tools/call":
      return call(request.params);
  }
}

type Reply =
  | { id: string | number; result: Awaited<ReturnType<typeof answer>> }
  | { id: string | number; error: { code: number; message: string } };

const write = (reply: Reply) =>
  process.stdout.write(`${JSON.stringify({ jsonrpc: "2.0", ...reply })}\n`);

readline.createInterface({ input: process.stdin }).on("line", (line) => {
  void (async () => {
    let json: unknown;
    try {
      json = JSON.parse(line);
    } catch {
      return;
    }
    const request = RequestSchema.safeParse(json);
    if (request.success) {
      write({ id: request.data.id, result: await answer(request.data) });
      return;
    }
    const other = OtherRequestSchema.safeParse(json);
    if (other.success) {
      write({
        id: other.data.id,
        error: { code: -32601, message: `No method ${other.data.method}.` },
      });
    }
  })();
});
