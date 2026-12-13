import { StringDecoder } from "node:string_decoder";
import { z } from "zod";
import { rexBlock, rexJson } from "../main/rexPanes";
import { writeToTerminal } from "../main/util";
import type { PhoneInput } from "../shared/phone";

const size = z.object({
  owner: z.string().nullish(),
  cell_width_px: z.number().optional(),
  cell_height_px: z.number().optional(),
});
export function paneSize(rexBlock: string) {
  return rexJson(["block", "call", "-s", rexBlock, "-b", rexBlock, "size", "{}"], size);
}
const devices = z.object({
  clients: z.array(
    z.object({
      client_id: z.string(),
      connection_state: z.string().optional(),
      info: z.object({ platform: z.string().optional() }).nullish(),
    }),
  ),
});

export function phoneOwner(owner: string | null | undefined, list: z.infer<typeof devices>) {
  return list.clients.some(
    (c) =>
      c.client_id === owner &&
      c.connection_state !== "disconnected" &&
      /^(ios|ipados|iphone|ipad|android)$/i.test(c.info?.platform ?? ""),
  );
}

const esc = "\x1b";
const erase = "\x1b_Ga=d,d=I,i=4217,q=2;\x1b\\";
export function kittyFrame(png: string, cols: number, rows: number, id = 4217) {
  let frame = "\x1b[H";
  for (let i = 0; i < png.length; i += 4096) {
    const command = i === 0 ? `a=T,f=100,t=d,q=2,i=${id},p=1,C=1,c=${cols},r=${rows},` : "q=2,";
    frame +=
      esc +
      "_G" +
      command +
      "m=" +
      Number(i + 4096 < png.length) +
      ";" +
      png.slice(i, i + 4096) +
      esc +
      "\\";
  }
  return frame;
}

export function phoneKeys(
  send: (event: PhoneInput) => void,
  columns: number,
  rows: number,
  desktop = false,
) {
  const decoder = new StringDecoder("utf8");
  let rest = "";
  let press: { x: number; y: number; dragged: boolean } | undefined;
  const pasteStart = "\x1b[200~",
    pasteEnd = "\x1b[201~";
  return (chunk: Buffer) => {
    rest += decoder.write(chunk);
    while (rest) {
      if (rest.startsWith(pasteStart)) {
        const end = rest.indexOf(pasteEnd);
        if (end < 0) {
          if (rest.length > 4 * 1024 * 1024) rest = "";
          return;
        }
        send({ text: rest.slice(pasteStart.length, end).replaceAll("\r\n", "\n") });
        rest = rest.slice(end + pasteEnd.length);
        continue;
      }
      if (rest.startsWith(esc)) {
        if (rest.length === 1) return;
        const body = rest.slice(1).match(/^\[[0-?]*[ -/]*[@-~]/u)?.[0];
        const control = body && esc + body;
        if (!control && rest.startsWith("\x1b[") && rest.length < 64) return;
        if (rest.startsWith("\x1b_")) {
          const end = rest.indexOf("\x1b\\");
          if (end < 0 && rest.length < 1024) return;
          rest = end < 0 ? "" : rest.slice(end + 2);
          continue;
        }
        rest = rest.slice(control?.length ?? 2);
        if (!control) continue;
        const mouse = control.match(/<(\d+);(\d+);(\d+)([Mm])$/);
        if (mouse) {
          const b = Number(mouse[1]),
            x = (Number(mouse[2]) - 0.5) / columns,
            y = (Number(mouse[3]) - 0.5) / rows;
          if (x < 0 || y < 0 || x >= 1 || y >= 1) continue;
          if (b === 64 || b === 65) {
            press = undefined;
            const step = desktop ? 2 : 3;
            send({ x, y, scroll: b === 64 ? -step : step });
          } else if (mouse[4] === "m") {
            if (
              press &&
              !press.dragged &&
              Math.abs(press.y - y) * rows < 1 &&
              Math.abs(press.x - x) * columns < 1
            )
              send({ x, y });
            press = undefined;
          } else if (b === 0) press = { x, y, dragged: false };
          else if (b === 32 && press) {
            if (y !== press.y) send({ x, y, scroll: (press.y - y) * rows });
            press = { x, y, dragged: true };
          }
        } else if (desktop && control === "\x1b[A") send({ key: "ArrowUp" });
        else if (desktop && control === "\x1b[B") send({ key: "ArrowDown" });
        else if (desktop && control === "\x1b[C") send({ key: "ArrowRight" });
        else if (desktop && control === "\x1b[D") send({ key: "ArrowLeft" });
        else if (["A", "B", "5~", "6~"].includes(control.slice(2))) {
          send({
            x: 0.5,
            y: 0.4,
            scroll: { A: -3, B: 3, "5~": -rows * 0.7, "6~": rows * 0.7 }[control.slice(2)],
          });
        }
        continue;
      }
      const text = rest.match(/^[\P{Cc}]+/u)?.[0];
      if (text) {
        send({ text });
        rest = rest.slice(text.length);
        continue;
      }
      const c = rest[0];
      rest = rest.slice(1);
      if (desktop && c === "\t") send({ key: "Tab" });
      if (desktop && c === "\x03") send({ key: "Escape" });
      if (c === "\r") send({ key: "Enter" });
      if (c === "\n") send({ text: "\n" });
      if (c === "\x7f" || c === "\b") send({ key: "Backspace" });
    }
  };
}

export function phoneDisplay(
  send: (
    packet:
      | { kind: "phone"; epoch: number; width: number; height: number }
      | { kind: "touch"; input: PhoneInput }
      | { kind: "painted"; epoch: number },
  ) => void,
  open: () => void,
  onCellSize: (width: number, height: number) => void,
) {
  let active = false,
    manual = false,
    epoch = 0,
    revision = 0,
    cols = 0,
    rows = 0,
    aspect = 2;
  let input: ReturnType<typeof phoneKeys> | undefined;
  let painted = false;
  function display(on: boolean) {
    const w = process.stdout.columns || 80,
      h = process.stdout.rows || 24;
    if (active === on && (!on || (cols === w && rows === h))) return;
    cols = w;
    rows = h;
    active = on;
    epoch++;
    painted = false;
    input = undefined;
    if (on) {
      open();
      input = phoneKeys(
        (event) => {
          if (painted || "text" in event || "key" in event) send({ kind: "touch", input: event });
        },
        cols,
        rows,
      );
      writeToTerminal("\x1b[?1002h\x1b[?1006h");
    } else writeToTerminal(`${erase}\x1b[?1006l\x1b[?1002l\x1b[2J\x1b[H`);
    const width = Math.max(375, Math.min(900, cols * 9));
    send({
      kind: "phone",
      epoch,
      width: on ? width : 0,
      height: on ? Math.min(1400, Math.max(220, Math.round((width * rows * aspect) / cols))) : 0,
    });
  }
  let resize: NodeJS.Timeout | undefined;
  function refresh() {
    clearTimeout(resize);
    const current = ++revision;
    resize = setTimeout(() => void detect(current), 90);
  }
  async function detect(current: number) {
    if (!rexBlock || !process.stdin.isTTY) return;

    try {
      const dimensions = await paneSize(rexBlock);
      if (current !== revision) return;
      if (dimensions.cell_width_px && dimensions.cell_height_px) {
        aspect = dimensions.cell_height_px / dimensions.cell_width_px;
        onCellSize(dimensions.cell_width_px, dimensions.cell_height_px);
      }
      const clients = await rexJson(["client", "ls", "--json"], devices);
      if (current !== revision) return;
      display(manual || phoneOwner(dimensions.owner, clients));
    } catch {
      if (current === revision && active) display(true);
    }
  }
  return {
    get active() {
      return active;
    },
    refresh,
    stop() {
      clearTimeout(resize);
      revision++;
      manual = false;
      display(false);
    },
    key(data: Buffer) {
      if (data.length === 1 && data[0] === 7) {
        revision++;
        manual = !active;
        display(manual);
        return true;
      }
      if (!input) return false;
      input(data);
      return true;
    },
    frame(id: number, png: string) {
      if (!active || id !== epoch) return;
      process.stdout.write(kittyFrame(png, cols, rows), () => {
        if (active && id === epoch) {
          painted = true;
          send({ kind: "painted", epoch });
        }
      });
    },
  };
}
