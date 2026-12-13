import { rexBlock } from "../main/rexPanes";
import { writeToTerminal } from "../main/util";
import type { PhoneInput } from "../shared/phone";
import { paneSize, phoneKeys } from "./mobile";

const esc = "\x1b";
const graphics = (command: string, payload = "") => `${esc}_G${command};${payload}${esc}\\`;
const home = "\x1b[H";
const remove = (id: number) => graphics(`a=d,d=I,i=${id},q=2`);

type DisplayPacket =
  | { kind: "touch"; input: PhoneInput }
  | { kind: "phone"; epoch: number; width: number; height: number; rows: number }
  | { kind: "painted"; epoch: number };

export function pixelSize(cols: number, rows: number, cw: number, ch: number) {
  const scale = Math.min(1, 4800 / (cols * cw), 3200 / (rows * ch));
  const cellHeight = Math.max(1, Math.floor(ch * scale));
  return {
    width: Math.min(4800, Math.max(1, Math.round((cols * cw * cellHeight) / ch))),
    height: rows * cellHeight,
  };
}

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
  let cellWidth = 18,
    cellHeight = 36,
    revision = 0;
  let resize: NodeJS.Timeout | undefined;
  function refresh(force = false) {
    const current = ++revision;
    const width = process.stdout.columns || 80;
    const height = process.stdout.rows || 24;
    if (cols || !rexBlock) configure(width, height, force);
    if (!rexBlock) return;
    clearTimeout(resize);
    if (cols && !force) resize = setTimeout(measure, 90, rexBlock);
    else measure(rexBlock);
    function measure(block: string) {
      void paneSize(block)
        .catch(() => null)
        .then((size) => {
          if (revision !== current) return;
          const cw = size?.cell_width_px,
            ch = size?.cell_height_px;
          const changed = !!cw && !!ch && (cw !== cellWidth || ch !== cellHeight);
          if (cw && ch && cw > 0 && ch > 0) {
            cellWidth = cw;
            cellHeight = ch;
          }
          configure(width, height, changed);
        });
    }
  }
  function configure(width: number, height: number, force: boolean) {
    if (!force && width === cols && height === rows) return;
    epoch++;
    cols = width;
    rows = height;
    input = phoneKeys(
      (event: PhoneInput) => send({ kind: "touch", input: event }),
      cols,
      rows,
      true,
    );
    writeToTerminal("\x1b[?1002h\x1b[?1006h");
    send({ kind: "phone", epoch, ...pixelSize(cols, rows, cellWidth, cellHeight), rows });
  }
  return {
    refresh,
    key(data: Buffer) {
      if (data.length === 1 && data[0] === 12) refresh(true);
      else input?.(data);
    },
    stop() {
      clearTimeout(resize);
      revision++;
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
