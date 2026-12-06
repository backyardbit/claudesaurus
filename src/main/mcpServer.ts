import readline from "node:readline";
import { z } from "zod";
import { type ChatMessage, sendToChat } from "./chatSocket";

const CELEBRATE = {
  name: "celebrate",
  title: "Celebrate",
  description:
    "Plays a short party animation in the Claudesaurus chat. Call it once, right after a pull request from this conversation is merged (for example when `gh pr merge` succeeds), and for nothing else.",
  inputSchema: {
    type: "object",
    properties: {
      pr: { type: "integer", description: "The number of the pull request that was merged." },
    },
    additionalProperties: false,
  },
  annotations: { readOnlyHint: true, openWorldHint: false },
};

const SPAWN_SUBAGENT = {
  name: "spawn_subagent",
  title: "Spawn subagent",
  description:
    "Starts a subagent: another coding agent in its own Rex pane, working in this folder on a task you give it. Use it whenever the user asks for a subagent or another agent, instead of a subagent tool of your own. It returns at once. When the subagent finishes, the chat sends you its reply in a <subagent-update> message, so never sleep, poll or wait for it: carry on, and end your turn when nothing is left. The subagent sees nothing of this conversation, so the task must be a complete brief.",
  inputSchema: {
    type: "object",
    properties: {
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
      isolation: {
        type: "string",
        enum: ["shared", "worktree"],
        description:
          "shared (the default) works in this folder. worktree gives the subagent its own git worktree and branch, made from HEAD without uncommitted changes, for work that edits code alongside you or other subagents.",
      },
    },
    required: ["title", "task"],
    additionalProperties: false,
  },
  annotations: { readOnlyHint: false, openWorldHint: false },
};

const LIST_SUBAGENTS = {
  name: "list_subagents",
  title: "List subagents",
  description:
    "Lists the subagents and watched commands this chat started, with their status (working, blocked on a permission prompt, done, failed, cancelled, or closed) and, for each that finished a turn, its last reply. Use it when the user asks about them. You do not need it to learn when one finishes: the chat tells you.",
  inputSchema: { type: "object", properties: {}, additionalProperties: false },
  annotations: { readOnlyHint: true, openWorldHint: false },
};

const CANCEL_SUBAGENT = {
  name: "cancel_subagent",
  title: "Cancel subagent",
  description:
    "Stops a running subagent's turn, or a watched command, by the id spawn_subagent or watch_command returned. Its pane closes by itself. Use it when the user asks to stop one, or to run fewer: then cancel the extras and start no replacements.",
  inputSchema: {
    type: "object",
    properties: { id: { type: "string", description: "The subagent's id, block:…" } },
    required: ["id"],
    additionalProperties: false,
  },
  annotations: { readOnlyHint: false, destructiveHint: false, openWorldHint: false },
};

const WATCH_COMMAND = {
  name: "watch_command",
  title: "Watch command",
  description:
    "Runs a shell command that finishes later in its own Rex pane, such as `gh pr checks 39 --watch`, a deploy, or a long build or test run, and returns at once. The user sees it in the chat while it runs. When it exits, the chat sends you its exit code and the end of its output in a <subagent-update> message. Use it instead of sleeping, polling, a background shell, or a blocking command whenever you would wait for something outside the chat. The command must exit by itself.",
  inputSchema: {
    type: "object",
    properties: {
      title: {
        type: "string",
        description: "What you are waiting for, in a few words, shown to the user: CI for #39.",
      },
      command: {
        type: "string",
        description: "The shell command, run with sh -c in the chat's folder.",
      },
    },
    required: ["title", "command"],
    additionalProperties: false,
  },
  annotations: { readOnlyHint: false, openWorldHint: true },
};

const MESSAGE_SUBAGENT = {
  name: "message_subagent",
  title: "Message subagent",
  description:
    "Sends a message to a subagent you started, by its id: the answer to a question it asked with ask_parent, a correction, or follow-up work. It is steered into the subagent's turn if it is working, and reopens it where it left off if it has finished. Returns at once; the subagent's reply comes to you in a <subagent-update> message when that turn ends.",
  inputSchema: {
    type: "object",
    properties: {
      id: { type: "string", description: "The subagent's id, block:…" },
      text: {
        type: "string",
        description: "The message. The subagent sees only this, not your conversation.",
      },
    },
    required: ["id", "text"],
    additionalProperties: false,
  },
  annotations: { readOnlyHint: false, destructiveHint: false, openWorldHint: false },
};

const ASK_PARENT = {
  name: "ask_parent",
  title: "Ask the agent that started you",
  description:
    "Asks the agent that started you a question, when you need a decision, knowledge or advice you do not have. It returns at once, and the answer arrives later as a message wrapped in <parent-message>. Carry on with work that does not depend on the answer, then end your turn; never sleep or poll for it.",
  inputSchema: {
    type: "object",
    properties: {
      question: {
        type: "string",
        description:
          "The question, with the context needed to answer it: that agent cannot see your conversation.",
      },
    },
    required: ["question"],
    additionalProperties: false,
  },
  annotations: { readOnlyHint: false, destructiveHint: false, openWorldHint: false },
};

const TOOLS = [
  CELEBRATE,
  SPAWN_SUBAGENT,
  LIST_SUBAGENTS,
  CANCEL_SUBAGENT,
  WATCH_COMMAND,
  MESSAGE_SUBAGENT,
  ...(process.env.CLAUDESAURUS_SUBAGENT === "1" ? [ASK_PARENT] : []),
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

const CelebrateInputSchema = z.object({ pr: z.number().int().optional() }).optional();

const SpawnInputSchema = z.object({
  agent: z.string().min(1).optional(),
  title: z.string().min(1),
  task: z.string().min(1),
  model: z.string().optional(),
  isolation: z.enum(["shared", "worktree"]).optional(),
});

const CancelInputSchema = z.object({ id: z.string().min(1) });

const MessageInputSchema = z.object({ id: z.string().min(1), text: z.string().min(1) });

const AskInputSchema = z.object({ question: z.string().min(1) });

const WatchInputSchema = z.object({ title: z.string().min(1), command: z.string().min(1) });

type Request = z.infer<typeof RequestSchema>;
type Call = Extract<Request, { method: "tools/call" }>["params"];
type Reply =
  | { id: string | number; result: Awaited<ReturnType<typeof answer>> }
  | { id: string | number; error: { code: number; message: string } };

const DEFAULT_PROTOCOL = "2025-06-18";

function write(reply: Reply) {
  process.stdout.write(`${JSON.stringify({ jsonrpc: "2.0", ...reply })}\n`);
}

function text(value: string, isError = false) {
  return { content: [{ type: "text", text: value }], isError };
}

type Parsed = { message: ChatMessage } | { refusal: string };

function chatMessage({ name, arguments: input }: Call): Parsed {
  switch (name) {
    case CELEBRATE.name:
      return {
        message: { type: "celebrate", pr: CelebrateInputSchema.safeParse(input).data?.pr ?? null },
      };
    case SPAWN_SUBAGENT.name: {
      const parsed = SpawnInputSchema.safeParse(input);
      if (!parsed.success) return { refusal: "spawn_subagent needs a title and a task." };
      return {
        message: {
          type: "spawnSubagent",
          ...parsed.data,
          agent: parsed.data.agent ?? null,
          model: parsed.data.model ?? null,
          isolation: parsed.data.isolation ?? "shared",
        },
      };
    }
    case MESSAGE_SUBAGENT.name: {
      const parsed = MessageInputSchema.safeParse(input);
      if (!parsed.success)
        return { refusal: "message_subagent needs the subagent's id and a text." };
      return { message: { type: "messageSubagent", ...parsed.data } };
    }
    case ASK_PARENT.name: {
      const parsed = AskInputSchema.safeParse(input);
      if (!parsed.success) return { refusal: "ask_parent needs a question." };
      return { message: { type: "askParent", question: parsed.data.question } };
    }
    case WATCH_COMMAND.name: {
      const parsed = WatchInputSchema.safeParse(input);
      if (!parsed.success) return { refusal: "watch_command needs a title and a command." };
      return { message: { type: "watchCommand", ...parsed.data } };
    }
    case CANCEL_SUBAGENT.name: {
      const parsed = CancelInputSchema.safeParse(input);
      if (!parsed.success) return { refusal: "cancel_subagent needs the subagent's id." };
      return { message: { type: "cancelSubagent", id: parsed.data.id } };
    }
    case LIST_SUBAGENTS.name:
      return { message: { type: "listSubagents" } };
    default:
      return { refusal: `No tool named ${name}.` };
  }
}

async function call(request: Call) {
  const parsed = chatMessage(request);
  if ("refusal" in parsed) return text(parsed.refusal, true);
  const { message } = parsed;
  const socket = process.env.CLAUDESAURUS_CHAT_SOCKET;
  if (!socket) return text("No chat is listening.", true);
  try {
    const reply = await sendToChat(socket, message);
    return text(reply ?? "The chat is celebrating.");
  } catch (error) {
    return text(error instanceof Error ? error.message : "The chat has closed.", true);
  }
}

async function answer(request: Request) {
  switch (request.method) {
    case "initialize":
      return {
        protocolVersion: request.params?.protocolVersion ?? DEFAULT_PROTOCOL,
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

async function handle(line: string) {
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
  if (!other.success) return;
  write({ id: other.data.id, error: { code: -32601, message: `No method ${other.data.method}.` } });
}

readline.createInterface({ input: process.stdin }).on("line", (line) => void handle(line));
