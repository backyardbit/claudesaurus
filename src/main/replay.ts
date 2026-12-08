import fs from "node:fs";
import type { MainMessage } from "../shared/protocol";
import type { Agent } from "./agent";

const PARAGRAPH =
  "This is replayed text, streamed in small pieces the way a real answer arrives, with `inline code`, **bold words** and enough length to wrap across several lines of the conversation. ";
const RECORDED_AGENT = { id: "claude-acp", name: "Claude" };
const RECORDED_FEATURES = { resume: true, steer: true, systemPrompt: true, embeddedContext: true };

function upgrade(message: MainMessage, sessionId: string): MainMessage {
  if (message.type === "turnEnded")
    return { ...message, sessionId: message.sessionId ?? sessionId };
  if (message.type !== "session") return message;
  const { agent = RECORDED_AGENT, features = RECORDED_FEATURES } = message.session;
  return { ...message, session: { ...message.session, agent, features } };
}

export function createReplayAgent(file: string, emit: (message: MainMessage) => void): Agent {
  let timer: NodeJS.Timeout | null = null;
  let sessionId = "";
  const stopTimer = () => {
    if (timer !== null) clearInterval(timer);
    timer = null;
  };
  const noop = async () => {};

  return {
    async start() {
      for (const line of fs.readFileSync(file, "utf8").split("\n")) {
        if (!line) continue;
        // SAFETY: the file is a messages.jsonl the debug capture wrote, one MainMessage a line.
        const message = upgrade(JSON.parse(line) as MainMessage, sessionId);
        if (message.type === "session") sessionId = message.session.sessionId;
        emit(message);
      }
    },
    async prompt(text) {
      emit({ type: "turnStarted", sessionId });
      if (text === "wait") return;
      const messageId = `replay-${Date.now()}`;
      const words = PARAGRAPH.split(/(?<= )/);
      let sent = 0;
      timer = setInterval(() => {
        const word = words[sent % words.length] ?? "";
        emit({
          type: "update",
          update: {
            sessionUpdate: "agent_message_chunk",
            content: { type: "text", text: sent > 0 && sent % 60 === 0 ? `\n\n${word}` : word },
            messageId,
          },
        });
        if (++sent < 240) return;
        stopTimer();
        emit({ type: "turnEnded", sessionId, stopReason: "end_turn" });
      }, 30);
    },
    steer: noop,
    async cancel() {
      stopTimer();
      emit({ type: "turnEnded", sessionId, stopReason: "cancelled" });
    },
    resolvePermission() {},
    answerQuestion() {},
    setConfig: async () => null,
    newSession: noop,
    listSessions: async () => emit({ type: "sessions", sessions: [] }),
    resume: noop,
    authenticate: noop,
    retryAuth: noop,
    dispose: stopTimer,
  };
}
