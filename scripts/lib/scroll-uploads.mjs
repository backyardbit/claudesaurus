import fs from "node:fs";

const trace = fs.openSync(process.env.SCROLL_TRACE, "a");
const end = "\x1b[?2026l";
const write = process.stdout.write;
let buffer = "";
process.stdout.write = function (chunk, ...args) {
  if (Buffer.isBuffer(chunk)) {
    buffer += chunk.toString("latin1");
    for (let i = buffer.indexOf(end); i >= 0; i = buffer.indexOf(end)) {
      const frame = buffer.slice(0, i);
      buffer = buffer.slice(i + end.length);
      let uploads = 0;
      let pixels = 0;
      for (const [, w, h] of frame.matchAll(/_Ga=[tT],f=32,s=(\d+),v=(\d+)/g)) {
        uploads++;
        pixels += Number(w) * Number(h);
      }
      if (frame.includes("\x1b_G"))
        fs.writeSync(trace, `${JSON.stringify({ time: Date.now(), uploads, pixels })}\n`);
    }
  }
  return write.call(this, chunk, ...args);
};
