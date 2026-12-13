import net from "node:net";
import { createInterface } from "node:readline";
import { z } from "zod";
import type { ChatOptions, ChatPage } from "../main/chatPage";
import { createPrHandler } from "../main/prIpc";
import { rexBlock } from "../main/rexPanes";
import { ErrorMessageSchema, writeToTerminal } from "../main/util";
import { TerminalThemeSchema } from "../shared/prFrame";
import type { ProjectEvent } from "../shared/projects";
import type { UiMessage } from "../shared/protocol";
import { watchChildren } from "./children";
import { focusReport, splitFocus } from "./focus";
import { readVideo } from "./media";
import { kittyFrame, phoneDisplay } from "./mobile";
import { offscreenPrototype } from "./offscreenPrototype";
import { uiRequest } from "./requests";
import { createRexView } from "./transcript";
import type { Viewer } from "./viewer";

const request = z.discriminatedUnion("kind", [
  z.object({
    kind: z.literal("splitFrame"),
    epoch: z.number().int(),
    png: z
      .string()
      .max(12000000)
      .regex(/^[a-zA-Z0-9+/]*=*$/),
  }),
  z.object({
    kind: z.literal("frame"),
    epoch: z.number().int(),
    png: z
      .string()
      .max(12000000)
      .regex(/^[a-zA-Z0-9+/]+=*$/),
  }),
  z.object({
    kind: z.literal("bands"),
    epoch: z.number().int(),
    bands: z
      .array(
        z.union([
          z
            .number()
            .int()
            .nonnegative()
            .transform((source) => ({ source })),
          z
            .string()
            .max(12000000)
            .regex(/^[a-zA-Z0-9+/]+=*$/)
            .transform((png) => ({ png })),
        ]),
      )
      .max(800),
  }),
  z.object({ kind: z.literal("caret"), x: z.number().min(0).max(1), y: z.number().min(0).max(1) }),
  z.object({ kind: z.literal("view"), view: z.enum(["chat", "rex"]) }),
  z.object({ kind: z.literal("focus"), focused: z.boolean() }),
  z.object({ kind: z.literal("ui"), message: uiRequest }),
  z.object({
    kind: z.literal("pr"),
    id: z.number().int(),
    operation: z.enum(["call", "handoff", "target", "video", "start", "watch", "report", "open"]),
    args: z.array(z.unknown()),
  }),
]);

export function openChatPage(
  options: ChatOptions & {
    viewer?: {
      name: "pr" | "projects";
      create: (emit: (event: ProjectEvent | boolean) => void) => Viewer;
    };
  },
): ChatPage {
  const name = process.env.NATIVE_TITLE;
  const initial = Number(process.env.NATIVE_PEER);
  const listener = Number(process.env.NATIVE_LISTENER);
  const theme = TerminalThemeSchema.nullable().parse(
    JSON.parse(process.env.NATIVE_THEME ?? "null"),
  );
  for (const key of ["NATIVE_TITLE", "NATIVE_PEER", "NATIVE_LISTENER", "NATIVE_THEME"])
    delete process.env[key];
  if (!name || !/^Claudesaurus[\uFE00-\uFE0F]{8}$/u.test(name))
    throw new Error("Start from the native launcher.");
  let client: net.Socket | null = null;
  let receive: (msg: UiMessage) => void;
  const transmit = <Payload>(payload: Payload, to = client) => {
    if (!to || client !== to || to.destroyed) return;
    if (to.writableLength > 32 * 1024 * 1024) {
      to.destroy();
      return;
    }
    to.write(`${JSON.stringify(payload)}\n`);
  };
  const clipboard = (text: string) => transmit({ kind: "copy", text });
  const viewer = options.viewer?.create((event) => transmit({ kind: "viewer", event }));
  const pr =
    viewer?.request ??
    createPrHandler({
      cwd: options.cwd,
      theme: () => theme,
      onCopy: clipboard,
      onQuit: options.onQuit,
      sendDraft: options.onDraft,
    });
  function connect(socket: net.Socket) {
    if (client) {
      socket.end('{"kind":"occupied"}\n');
      return;
    }
    client = socket;
    options.onNavigate();
    transmit({
      kind: "connected",
      titleVersion: 2,
      view: options.viewer?.name ?? "ui",
      replay: Boolean(process.env.CLAUDESAURUS_REPLAY),
      offscreen: Boolean(prototype),
    });
    transmit({ kind: "views", cursor: Boolean(phone), clip: process.env.NATIVE_CLIP });
    prototype?.refresh();
    void phone?.refresh();
    watchChildren((child) => transmit({ kind: "child", ...child }));
    if (viewer) transmit({ kind: "viewerReady" });
    socket.on("error", () => socket.destroy());
    socket.on("close", () => {
      if (socket !== client) return;
      client = null;
      prototype?.stop();
      phone?.stop();
      watchChildren(null);
      terminal.moveCaret(null);
      terminal.showRex(false);
      options.onFocus(false);
      options.onNavigate();
    });
    const input = createInterface({ input: socket });
    input.on("error", () => socket.destroy());
    input.on("line", (line) => {
      if (client !== socket) return;
      try {
        const data = request.parse(JSON.parse(line));
        if (data.kind === "splitFrame" && process.env.CLAUDESAURUS_REPLAY) {
          const { epoch, png } = data;
          if (png)
            process.stdout.write(
              kittyFrame(png, process.stdout.columns, process.stdout.rows, 4218),
              () => transmit({ kind: "splitPainted", epoch }, socket),
            );
          else writeToTerminal("\x1b_Ga=d,d=I,i=4218,q=2;\x1b\\");
        }
        if (data.kind === "bands") prototype?.paint(data.epoch, data.bands);
        if (data.kind === "frame") phone?.frame(data.epoch, data.png);
        if (data.kind === "caret" && phone && !phone.active) terminal.moveCaret(data);
        if (data.kind === "view") terminal.showRex(data.view === "rex");
        if (data.kind === "focus") {
          options.onFocus(data.focused);
          if (data.focused) void phone?.refresh();
        }
        if (data.kind === "ui") {
          receive(data.message);
        }
        if (data.kind === "pr") {
          const { id } = data;
          const result =
            data.operation === "video" && !viewer
              ? readVideo(data.args)
              : pr(data.operation, ...data.args);
          void result.then(
            (value) => transmit({ kind: "pr", id, value }, socket),
            (error) => transmit({ kind: "pr", id, error: ErrorMessageSchema.parse(error) }, socket),
          );
        }
      } catch {
        transmit({
          kind: "event",
          message: { type: "error", message: "Invalid native request", fatal: false },
        });
      }
    });
  }
  const server = net.createServer(connect);
  const title = () => writeToTerminal(`\x1b]2;${name}\x07`);
  title();
  const focus = splitFocus(rexBlock);
  const input = process.stdin;
  if (input.isTTY) input.setRawMode(true);
  writeToTerminal("\x1b[?25l\x1b[?2004h\x1b[?1004h");
  input.on("data", (key: Buffer) => {
    const text = key.toString();
    if (text === "\x11") options.onQuit();
    const focused = focusReport(text);
    if (client && focused !== undefined) {
      if (prototype) {
        if (focused) prototype.refresh();
        options.onFocus(focused);
        return;
      }
      const socket = client;
      void focus(focused, () => transmit({ kind: "rexFocus" }, socket));
      void phone?.refresh();
      return;
    }
    if (prototype && client) return prototype.key(key);
    if (client && phone?.key(key)) return;
    if (text === "\t") transmit({ kind: "toggle" });
  });
  for (const signal of ["SIGHUP", "SIGTERM", "SIGINT"]) process.once(signal, options.onQuit);
  const terminal = createRexView(
    (text) => writeToTerminal(text),
    () => process.stdout.columns ?? 80,
    () => process.stdout.rows ?? 24,
    options.history,
  );
  const prototype =
    !viewer && process.env.NATIVE_OFFSCREEN === "1" ? offscreenPrototype(transmit) : null;
  const phone =
    viewer || prototype
      ? null
      : phoneDisplay(
          transmit,
          () => {
            terminal.moveCaret(null);
            terminal.showRex(false);
          },
          (width, height) =>
            transmit({
              kind: "rexGrid",
              width,
              height,
              columns: process.stdout.columns,
              rows: process.stdout.rows,
            }),
        );
  process.stdout.on("resize", () => {
    if (!client) return;
    if (prototype) return prototype.refresh();
    terminal.resize();
    transmit({ kind: "rexResize" });
    void phone?.refresh();
  });
  return {
    root: {
      setClipboard: clipboard,
      setTitle: title,
      stop(restart = false) {
        prototype?.stop();
        phone?.stop();
        terminal.stop();
        if (input.isTTY) input.setRawMode(false);
        writeToTerminal("\x1b[0m\x1b[?1004l\x1b[?2004l\x1b[?25h\r\n");
        server.close();
        if (!client || client.destroyed) process.exit(0);
        const socket = client;
        client = null;
        socket.end(`${JSON.stringify({ kind: restart ? "restart" : "shutdown" })}\n`, () =>
          process.exit(0),
        );
        setTimeout(() => process.exit(0), 1500).unref();
      },
    },
    theme: () => theme,
    observe: terminal.observe,
    send(message) {
      transmit({ kind: "event", message });
    },
    onMessage(handle) {
      receive = handle;
      connect(new net.Socket({ fd: initial, readable: true, writable: true }));
      server.listen({ fd: listener });
    },
  };
}
