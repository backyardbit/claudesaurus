import { writeToTerminal } from "../main/util";
import type { PhoneInput } from "../shared/phone";
import { phoneKeys } from "./mobile";

const esc = "\x1b";
const graphics = (command: string, payload = "") => `${esc}_G${command};${payload}${esc}\\`;
const home = "\x1b[H";
const remove = (id: number) => graphics(`a=d,d=I,i=${id},q=2`);

type DisplayPacket =
  | { kind: "touch"; input: PhoneInput }
  | { kind: "phone"; epoch: number; width: number; height: number; rows: number }
  | { kind: "painted"; epoch: number };

export function offscreenPrototype(send: (packet: DisplayPacket) => void) {
  let ids: number[] = [];
  let presented = 0;
  let cols = 0,
    rows = 0,
    epoch = 0;
  let input: ReturnType<typeof phoneKeys> | undefined;
  function clear() {
    writeToTerminal(`${ids.map(remove).join("")}\x1b[2J${home}`);
    ids = [];
  }
  function refresh(force = false) {
    const width = process.stdout.columns || 80;
    const height = process.stdout.rows || 24;
    if (!force && width === cols && height === rows) return;
    epoch++;
    cols = width;
    rows = height;
    const cell = Math.max(1, Math.min(9, Math.floor(2400 / cols), Math.floor(1600 / rows)));
    input = phoneKeys(
      (event: PhoneInput) => send({ kind: "touch", input: event }),
      cols,
      rows,
      true,
    );
    writeToTerminal("\x1b[?1002h\x1b[?1006h");
    send({ kind: "phone", epoch, width: cols * cell, height: rows * cell * 2, rows });
  }
  return {
    refresh,
    key(data: Buffer) {
      if (data.length === 1 && data[0] === 12) refresh(true);
      else input?.(data);
    },
    stop() {
      epoch++;
      clear();
      input = undefined;
      cols = rows = 0;
      writeToTerminal("\x1b[?1006l\x1b[?1002l");
    },
    paint(id: number, bands: ({ png: string } | { source: number })[]) {
      if (id !== epoch) return;
      if (bands.length !== rows) return refresh(true);
      const used = new Set<number>();
      for (const band of bands) {
        if ("source" in band) {
          const { source } = band;
          if (!ids[source] || used.has(source)) return refresh(true);
          used.add(source);
        }
      }
      const free = Array.from({ length: rows }, (_, i) => i).filter((i) => !used.has(i));
      const next: number[] = [];
      let output = presented === epoch ? "" : ids.map(remove).join("");
      if (presented !== epoch) ids = [];
      presented = epoch;
      for (const [y, band] of bands.entries()) {
        const source = "source" in band ? band.source : free.shift();
        if (source === undefined) return refresh(true);
        const image = ids[source] ?? 5000 + source;
        next.push(image);
        if ("source" in band && source === y) continue;
        output += `\x1b[${y + 1};1H`;
        const placement = `i=${image},p=1,C=1,c=${cols},r=1,q=2`;
        if ("source" in band) {
          output += graphics(`a=p,${placement}`);
        } else {
          for (let i = 0; i < band.png.length; i += 4096) {
            const head = i === 0 ? `a=T,f=100,t=d,${placement}` : "q=2";
            output += graphics(
              `${head},m=${Number(i + 4096 < band.png.length)}`,
              band.png.slice(i, i + 4096),
            );
          }
        }
      }
      ids = next;
      process.stdout.write(output ? `\x1b[?2026h${output}${home}\x1b[?2026l` : "", () => {
        if (epoch === id) send({ kind: "painted", epoch });
      });
    },
  };
}
