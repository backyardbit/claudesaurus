import { text } from "node:stream/consumers";
import { expect, test } from "vitest";
import { CursorFrames } from "./rexCursor";

const begin = "\x1b[?2026h";
const end = "\x1b[?2026l";
const tile = "\x1b[1;1H\x1b_Ga=T;AAAA\x1b\\";

test("each synchronized image frame ends at the caret even when split across reads", async () => {
  const data = begin + tile + end + begin + tile + end;
  for (let i = 0; i <= data.length; i++) {
    const frames = new CursorFrames();
    frames.move(0.5, 0.75, 80, 24);
    frames.write(data.slice(0, i));
    frames.end(data.slice(i));
    const caret = "\x1b[19;41H";
    expect(await text(frames)).toBe(caret + (begin + tile + caret + end).repeat(2));
  }
});

test("moving while a tile is in flight leaves its image bytes intact", async () => {
  const frames = new CursorFrames();
  frames.write(begin + tile.slice(0, -3));
  frames.move(0.5, 0.5, 80, 24);
  frames.move(1, 1, 42, 12);
  frames.write(tile.slice(-3) + end);
  frames.move(1, 1, 42, 12);
  frames.move(NaN, 0, 80, 24);
  frames.move(1, 1, 80, 24);
  frames.end();
  expect(await text(frames)).toBe(`${begin + tile}\x1b[12;42H${end}\x1b[24;80H`);
});

test("the composer owns the visible caret while Rex tracks its cell", async () => {
  const frames = new CursorFrames();
  const hide = "\x1b[?25l";
  frames.write(hide);
  frames.move(0.25, 0.5, 80, 24);
  frames.move(0.25, 0.5, 120, 40);
  frames.end(begin + tile + end);
  expect(await text(frames)).toBe(`${hide}\x1b[13;21H\x1b[21;31H${begin}${tile}\x1b[21;31H${end}`);
});
