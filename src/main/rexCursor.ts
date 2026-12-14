import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { createInterface } from "node:readline";
import { Transform } from "node:stream";

const begin = Buffer.from("\x1b[?2026h");
const end = Buffer.from("\x1b[?2026l");
const EMPTY = Buffer.alloc(0);

export class CursorFrames extends Transform {
  private tail = EMPTY;
  private drawing = false;
  private position = "";
  private positionBytes = EMPTY;

  move(x: number, y: number, cols: number, rows: number) {
    if (![x, y, cols, rows].every(Number.isFinite) || cols < 1 || rows < 1) return;
    const cell = (fraction: number, size: number) =>
      Math.max(1, Math.min(size, Math.floor(fraction * size) + 1));
    const next = `\x1b[${cell(y, rows)};${cell(x, cols)}H`;
    if (this.position === next) return;
    this.position = next;
    this.positionBytes = Buffer.from(next);
    if (!this.drawing && !this.tail.length) this.push(this.positionBytes);
  }

  override _transform(chunk: Buffer, _encoding: BufferEncoding, done: () => void) {
    const data = this.tail.length ? Buffer.concat([this.tail, chunk]) : chunk;
    let start = 0;
    let copied = 0;
    let parts: Buffer[] | null = null;
    while (start < data.length) {
      const marker = this.drawing ? end : begin;
      const at = data.indexOf(marker, start);
      if (at === -1) break;
      if (this.drawing && this.positionBytes.length) {
        if (!parts) parts = [];
        if (at > copied) parts.push(data.subarray(copied, at));
        parts.push(this.positionBytes, marker);
        copied = at + marker.length;
      }
      this.drawing = !this.drawing;
      start = at + marker.length;
    }
    const esc = data.lastIndexOf(27);
    const marker = this.drawing ? end : begin;
    const cut =
      esc >= start &&
      data.length - esc < marker.length &&
      marker.subarray(0, data.length - esc).equals(data.subarray(esc))
        ? esc
        : data.length;
    if (parts) {
      if (cut > copied) parts.push(data.subarray(copied, cut));
      this.push(Buffer.concat(parts));
    } else if (cut > 0) {
      this.push(cut === data.length ? data : data.subarray(0, cut));
    }
    this.tail = cut < data.length ? Buffer.from(data.subarray(cut)) : EMPTY;
    done();
  }
  override _flush(done: () => void) {
    if (this.tail.length) this.push(this.tail);
    done();
  }
}

export function rexCursor() {
  const { stdin, stdout } = process;
  if (!stdin.isTTY || !stdout.isTTY || process.env.PIXEL_EMBED || process.env.PIXEL_TERMINAL_STREAM)
    return;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "cs-"));
  const socket = path.join(dir, "tty");
  const frames = new CursorFrames();
  let terminal: net.Socket | undefined;
  const server = net.createServer((connection) => {
    server.close();
    terminal = connection;
    stdin.setRawMode(true);
    stdin.pipe(connection);
    connection.pipe(frames).pipe(stdout, { end: false });
    connection.on("error", () => connection.destroy());
    connection.on("close", () => stdin.unpipe(connection).pause());
  });
  const caret = net.createServer((connection) => {
    caret.close();
    connection.on("error", () => connection.destroy());
    createInterface({ input: connection }).on("line", (line) => {
      const [x, y] = line.split(" ");
      frames.move(Number(x), Number(y), stdout.columns, stdout.rows);
    });
  });
  server.listen(socket);
  caret.listen(`${socket}.caret`);
  return {
    socket,
    close() {
      if (server.listening) server.close();
      if (caret.listening) caret.close();
      if (terminal) {
        stdin.unpipe(terminal).pause();
        stdin.setRawMode(false);
        terminal.destroy();
        stdout.write(
          "\x1b[?2026l\x1b[?2048l\x1b[?2004l\x1b[?1004l\x1b[?1016l\x1b[?1006l\x1b[?1003l\x1b[0 q\x1b[?25h\x1b[?1049l",
        );
      }
      fs.rmSync(dir, { force: true, recursive: true });
    },
  };
}
