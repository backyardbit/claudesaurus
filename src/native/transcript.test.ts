import { stripVTControlCharacters } from "node:util";
import { expect, test } from "vitest";
import type { MainMessage } from "../shared/protocol";
import { uiRequest } from "./requests";
import { createRexView, createTranscript } from "./transcript";

function chat(columns = 160) {
  let output = "";
  const event = createTranscript(
    (data) => {
      output += data;
    },
    () => columns,
    () => 24,
  );
  const text = (body: string) =>
    event({
      type: "update",
      update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: body } },
    });
  const finish = () => {
    event({ type: "turnEnded", sessionId: "1", stopReason: "end_turn" });
    return stripVTControlCharacters(output.replaceAll(`${"\n".repeat(7)}\x1b[7A`, "")).trim();
  };
  return { text, event, finish, raw: () => output };
}
test("Rex formats the same message across arbitrary stream boundaries", () => {
  const source =
    "# My heading\n- **Hello** world\n\n```html\n<button>Try</button>\n```\n\n```js\nconst n=1;\n```\nEnd.";
  const a = chat();
  a.text(source);
  const b = chat();
  for (const ch of source) b.text(ch);
  const answer = b.finish();
  expect(answer).toBe(a.finish());
  expect(answer).toContain("•  Hello world");
  expect(answer).toContain("HTML preview");
  expect(answer).not.toContain("<button>");
  expect(answer).toContain("const n=1;");
  expect(answer).toContain("End.");
});
test("The Rex terminal never interprets control codes from messages or tools", () => {
  const c = chat();
  const body = "before\x1b]52;c;dGVzdA==\x07\u009b2Jafter";
  c.text(body);
  c.event({ type: "update", update: { sessionUpdate: "tool_call", toolCallId: "1", title: body } });
  c.event({ type: "userMessage", images: [], text: body });
  for (const sequence of ["\x1b]", "\u009b", "\x07"]) expect(c.raw()).not.toContain(sequence);
  expect(c.raw()).not.toContain("?1049h");
  expect(c.raw()).not.toContain("?1000h");
  expect(c.finish().split("before")).toHaveLength(4);
});
test("Reserving the composer space never loses a chunk at the right edge", () => {
  const c = chat(22);
  const target = "0123456789".repeat(12);
  for (const ch of target) c.text(ch);
  const rows = c.finish().split("\r\n");
  expect(rows.length).toBeGreaterThan(5);
  expect(rows.every((r) => r.length < 22)).toBe(true);
  expect(rows.join("").replace(/\s+/g, "")).toBe(`✳Claude${target}`);
});

test("Native chat accepts complete permission and image messages and rejects missing fields", () => {
  expect(uiRequest.safeParse({ type: "permission", optionId: "allow" }).success).toBe(false);
  expect(
    uiRequest.safeParse({ type: "permission", requestId: "request", optionId: null }).success,
  ).toBe(true);
  expect(
    uiRequest.safeParse({
      type: "prompt",
      text: "",
      images: [{ mimeType: "image/png", data: "QQ==" }],
    }).success,
  ).toBe(true);
  expect(
    uiRequest.safeParse({
      type: "answer",
      requestId: "r",
      answer: { action: "accept", content: { k: ["x"] } },
    }).success,
  ).toBe(true);
  expect(uiRequest.safeParse({ type: "prompt", text: "message" }).success).toBe(false);
});

test("Chat has no terminal copy and Rex scroll catches up once on demand", () => {
  let output = "";
  const history: MainMessage[] = [];
  const pane = createRexView(
    (data) => {
      output += data;
    },
    () => 100,
    () => 24,
    () => history,
  );
  function append(text: string) {
    const message: MainMessage = { type: "userMessage", text, images: [] };
    pane.observe(message);
    history.push(message);
  }
  append("first");
  expect(output).toContain("\x1b[?1049h");
  expect(stripVTControlCharacters(output)).toBe("");
  pane.showRex(true);
  expect(output).toContain("\x1b[?1049l");
  append("second");
  expect(output).toContain("first");
  expect(output).toContain("second");
  output = "";
  pane.showRex(false);
  pane.showRex(false);
  append("third");
  expect(output.match(/1049h/g)).toHaveLength(1);
  expect(stripVTControlCharacters(output)).toBe("");
  pane.showRex(true);
  pane.showRex(true);
  expect(output).not.toContain("first");
  expect(output).not.toContain("second");
  expect(output.match(/third/g)).toHaveLength(1);
  pane.showRex(false);
  output = "";
  pane.stop();
  expect(output).toContain("\x1b[?1049l");
  expect(stripVTControlCharacters(output)).toBe("");
});

test("Rex tracks the chat caret across grid changes and releases it for scrollback", () => {
  const writes: string[] = [];
  let width = 80;
  const pane = createRexView(
    (data) => writes.push(data),
    () => width,
    () => 20,
    () => [],
  );
  writes.length = 0;
  pane.moveCaret({ x: 0.25, y: 0.75 });
  pane.moveCaret({ x: 0.251, y: 0.75 });
  expect(writes).toEqual(["\x1b[16;21H\x1b[?25h"]);
  width = 40;
  pane.resize();
  expect(writes.at(-1)).toBe("\x1b[16;11H");
  pane.moveCaret({ x: 1, y: 0 });
  expect(writes.at(-1)).toBe("\x1b[1;40H");
  pane.showRex(true);
  expect(writes.at(-2)).toBe("\x1b[?25l");
  writes.length = 0;
  pane.moveCaret({ x: 1, y: 1 });
  pane.resize();
  expect(writes).toEqual([]);
  pane.showRex(false);
  pane.moveCaret({ x: 0, y: 1 });
  expect(writes.at(-1)).toBe("\x1b[20;1H\x1b[?25h");
  pane.moveCaret(null);
  pane.resize();
  expect(writes.at(-1)).toBe("\x1b[?25l");
});
