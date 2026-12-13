import { stripVTControlCharacters } from "node:util";
import type { MainMessage } from "../shared/protocol";
import { createMarkdown } from "./markdown";

const clean = (s: string) =>
  s
    .replaceAll("\r\n", "\n")
    .replaceAll("\t", "  ")
    .replace(/[^\P{Cc}\n]/gu, " ");
const accent = "\x1b[38;2;217;119;87m";
const reset = "\x1b[0m";
const muted = "\x1b[2m";

export function createTranscript(
  write: (data: string) => void,
  columns: () => number,
  rows: () => number,
) {
  let column = 0;
  function padded(value: string) {
    const n = Math.max(0, Math.min(7, rows() - 1));
    write(n ? `${value}${"\n".repeat(n)}\x1b[${n}A` : value);
  }
  let last = "";
  let agent = "Claude";
  const tools = new Set<string>();
  let markdown: ReturnType<typeof createMarkdown> | null = null;
  function finish() {
    if (markdown) padded(markdown("", true));
    markdown = null;
    last = "";
  }
  function row(prefix: string, body: string, key = "") {
    const start = key && last === key ? "" : `\r\n\r\n  ${prefix}${reset}`;
    if (start) finish();
    last = key;
    const plain = clean(body);
    if (key.startsWith("agent_message_chunk:")) markdown ??= createMarkdown();
    const content = markdown ? markdown(plain) : plain;
    if (!content && !start) return;
    let text = start;
    if (start) column = 2 + [...stripVTControlCharacters(prefix)].length;
    const width = columns();
    for (const ch of content.match(/(?!\n)\p{Cc}\[[0-9;]*m|./gsu) ?? []) {
      if (ch.startsWith("\x1b")) {
        text += ch;
        continue;
      }
      if (ch === "\n") {
        column = 2;
        text += "\r\n  ";
        continue;
      }
      const cells = /[\p{M}\u200d]/u.test(ch)
        ? 0
        : /[\p{Ideographic}\p{Extended_Pictographic}\u3000-\u30ff\uac00-\ud7a3\uff01-\uff60]/u.test(
              ch,
            )
          ? 2
          : 1;
      if (column + cells >= width) {
        text += "\r\n  ";
        column = 2;
      }
      column += cells;
      text += ch;
    }
    padded(text);
  }

  return (message: MainMessage) => {
    switch (message.type) {
      case "session":
        agent = clean(message.session.agent.name);
        markdown = null;
        tools.clear();
        last = "";
        padded(
          `\x1b[3J\x1b[2J\x1b[H\r\n  ${accent}✳  Claudesaurus${reset}   ${muted}${clean(message.session.cwd)}${reset}\r\n`,
        );
        break;
      case "userMessage":
        row("\x1b[1mYou   ", message.text || `[${message.images.length} image(s)]`);
        break;
      case "update": {
        const u = message.update;
        if (u.sessionUpdate === "user_message_chunk" || u.sessionUpdate === "agent_message_chunk") {
          const user = u.sessionUpdate === "user_message_chunk";
          const body = u.content.type === "text" ? u.content.text : `[${u.content.type}]`;
          row(
            user ? "\x1b[1mYou   " : `${accent}✳  ${agent}   `,
            body,
            `${u.sessionUpdate}:${u.messageId ?? ""}`,
          );
        } else if (u.sessionUpdate === "tool_call" || u.sessionUpdate === "tool_call_update") {
          if (!tools.has(u.toolCallId) && u.title) {
            tools.add(u.toolCallId);
            row(`${muted}▸  ${clean(u.title)}`, "");
          }
          if (u.status === "failed")
            row("\x1b[31mTool failed   ", u.title ?? "See details in Chat");
        }
        break;
      }
      case "permissionRequest":
        row(`${accent}Permission requested   `, message.toolCall.title ?? "Open Chat to review");
        break;
      case "question":
        row(`${accent}Question   `, message.question.message);
        break;
      case "error":
        row("\x1b[31mError   ", message.message);
        break;
      case "historyLoaded":
      case "turnEnded":
        finish();
        break;
    }
  };
}

export function createRexView(
  write: (data: string) => void,
  columns: () => number,
  rows: () => number,
  history: () => readonly MainMessage[],
) {
  const render = createTranscript(write, columns, rows);
  const cover = "\x1b[?1049h\x1b[?25l\x1b[2J\x1b[H";
  const uncover = "\x1b[?1049l\x1b[?25l";
  let shown = false;
  let cursor = 0;
  let caret: { x: number; y: number } | null = null;
  let position = "";
  function moveCaret(point: typeof caret) {
    if (shown) return;
    caret = point;
    const cell = (fraction: number, size: number) =>
      Math.max(1, Math.min(size, Math.floor(fraction * size) + 1));
    const next = point ? `\x1b[${cell(point.y, rows())};${cell(point.x, columns())}H` : "";
    if (position === next) return;
    write(next ? next + (position ? "" : "\x1b[?25h") : "\x1b[?25l");
    position = next;
  }
  write(cover);
  function showRex(visible: boolean) {
    if (visible === shown) return;
    if (visible) moveCaret(null);
    shown = visible;
    const messages = history();
    if (!shown) {
      cursor = messages.length;
      write(cover);
      return;
    }
    write(uncover);
    for (const message of messages.slice(cursor)) render(message);
  }
  function observe(message: MainMessage) {
    if (message.type === "connecting" || message.type === "session") cursor = 0;
    if (shown) render(message);
  }
  function stop() {
    if (!shown) write(`${uncover}\x1b[3J\x1b[2J\x1b[H`);
  }
  return { showRex, observe, stop, moveCaret, resize: () => moveCaret(caret) };
}
