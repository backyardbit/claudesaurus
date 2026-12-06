import readline from "node:readline";

const asks = [
  [
    "elicitation/create",
    {
      sessionId: "thread-of-a-subagent",
      mode: "form",
      message: "Which color?",
      requestedSchema: {
        type: "object",
        properties: { color: { type: "string", oneOf: [{ const: "Blue", title: "Blue" }] } },
      },
    },
  ],
  [
    "_x.ai/ask_user_question",
    {
      sessionId: "s",
      toolCallId: "g",
      questions: [{ question: "Which color?", options: [{ label: "Blue" }], multiSelect: null }],
      mode: "default",
    },
  ],
  [
    "cursor/ask_question",
    {
      toolCallId: "c",
      questions: [{ id: "q", prompt: "Which color?", options: [{ id: "b", label: "Blue" }] }],
    },
  ],
  [
    "elicitation/create",
    {
      sessionId: "s",
      mode: "url",
      message: "Sign in to Linear",
      url: "javascript:alert(1)",
      elicitationId: "unsafe",
    },
  ],
  [
    "elicitation/create",
    {
      sessionId: "s",
      mode: "url",
      message: "Sign in to Linear",
      url: "https://example.com/login",
      elicitationId: "login",
    },
  ],
];

let capabilities = null;

let next = 1;
const waiting = new Map();
const send = (message) =>
  process.stdout.write(`${JSON.stringify({ jsonrpc: "2.0", ...message })}\n`);
const request = (method, params) =>
  new Promise((resolve) => {
    const id = `agent-${next++}`;
    waiting.set(id, resolve);
    send({ id, method, params });
  });

async function prompt(id) {
  const replies = [];
  for (const [method, params] of asks) replies.push(await request(method, params));
  send({ method: "elicitation/complete", params: { elicitationId: "login" } });
  send({
    method: "session/update",
    params: {
      sessionId: "s",
      update: {
        sessionUpdate: "agent_message_chunk",
        content: { type: "text", text: JSON.stringify({ replies, capabilities }) },
      },
    },
  });
  send({ id, result: { stopReason: "end_turn" } });
}

readline.createInterface({ input: process.stdin }).on("line", (line) => {
  const message = JSON.parse(line);
  if (message.method === undefined) {
    waiting.get(message.id)?.(message.result ?? message.error);
    waiting.delete(message.id);
  } else if (message.method === "initialize") {
    capabilities = message.params.clientCapabilities;
    send({
      id: message.id,
      result: { protocolVersion: 1, agentCapabilities: {}, authMethods: [] },
    });
  } else if (message.method === "session/new") {
    send({ id: message.id, result: { sessionId: "s" } });
  } else if (message.method === "session/prompt") {
    void prompt(message.id);
  } else if (message.id !== undefined) {
    send({ id: message.id, error: { code: -32601, message: "Method not found" } });
  }
});
