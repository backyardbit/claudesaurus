import path from "node:path";
import { z } from "zod";
import {
  PROJECTS_CHANNEL,
  PROJECTS_EVENT_CHANNEL,
  PROJECTS_FOCUS_CHANNEL,
  PROJECTS_METHODS,
} from "../shared/projects";
import { startDebugCapture } from "./debug";
import { openPage } from "./page";
import { createProjectsClient, ProjectsRequestError } from "./projects/api";
import { claudeIconFontUrl } from "./projects/iconFont";
import { PROJECTS_INPUTS } from "./projects/inputs";
import { openInTerminalBrowser, opensInTerminalBrowser } from "./projects/links";
import { readClaudeSignIn } from "./projects/signIn";
import { watchProject } from "./projects/stream";
import { openInRexClient } from "./rexPanes";
import { CLEAR_STATUS, encodeStatus } from "./status";
import { writeToTerminal } from "./util";

const MethodSchema = z.enum(PROJECTS_METHODS);
const WatchedSchema = z.string().nullable();
const StatusSchema = z.object({
  state: z.enum(["idle", "working", "blocked"]),
  message: z.string().nullable(),
});
const LinkSchema = z.string().regex(/^https:\/\/[^\s]+$/);
const PROJECT_ARG = /^chan_[A-Za-z0-9_-]{1,120}$/;
const WRITES: ReadonlySet<string> = new Set([
  "send",
  "choose",
  "press",
  "updateThread",
  "markRead",
]);
const readOnly = process.env.CLAUDESAURUS_PROJECTS_READ_ONLY === "1";

function main() {
  let watched: { projectId: string; stop(): void } | null = null;
  const watch = (projectId: string | null) => {
    if (watched?.projectId === projectId) return;
    watched?.stop();
    watched = null;
    if (projectId === null) return;
    const stream = watchProject({
      projectId,
      signIn: readClaudeSignIn,
      onEvent(event) {
        if (!webContents.isDestroyed()) webContents.send(PROJECTS_EVENT_CHANNEL, event);
      },
    });
    watched = { projectId, stop: stream.stop };
  };
  const close = () => {
    watch(null);
    writeToTerminal(CLEAR_STATUS);
    root.stop();
  };
  const { root, view } = openPage({
    name: "Claude Projects",
    html: path.join("projects", "index.html"),
    onQuit: close,
    onFocus(focused) {
      if (!view.webContents.isDestroyed()) view.webContents.send(PROJECTS_FOCUS_CHANNEL, focused);
    },
  });
  root.setTitle("Claude Projects");
  const debugDir = process.env.CLAUDESAURUS_DEBUG_DIR;
  if (debugDir) startDebugCapture(debugDir, view.webContents, root);

  const client = createProjectsClient({ signIn: readClaudeSignIn });
  const { webContents } = view;

  webContents.ipc.handle(PROJECTS_CHANNEL, (event, operation: string, ...args) => {
    if (event.senderFrame !== webContents.mainFrame) {
      throw new Error("Only the viewer page may ask.");
    }
    if (operation === "start") {
      const asked = process.argv.slice(2).find((arg) => PROJECT_ARG.test(arg)) ?? null;
      return { projectId: asked, iconFont: claudeIconFontUrl() };
    }
    if (operation !== "call") throw new Error(`No such request: ${operation}`);
    const method = MethodSchema.parse(args[0]);
    if (readOnly && WRITES.has(method)) {
      throw new ProjectsRequestError("This pane was opened read-only, so nothing was sent.");
    }
    const input = PROJECTS_INPUTS[method].safeParse(args[1]);
    if (!input.success) throw new ProjectsRequestError(`That is not a request ${method} takes.`);
    // SAFETY: the input was just parsed by this method's own schema, which TypeScript cannot
    // pair with the method across the union. The client checks every id before it reaches a URL.
    return client[method](input.data as never);
  });

  webContents.ipc.on(PROJECTS_CHANNEL, (event, operation: string, text) => {
    if (event.senderFrame !== webContents.mainFrame) return;
    if (operation === "copy") root.setClipboard(z.string().parse(text));
    if (operation === "quit") close();
    if (operation === "report") {
      const status = StatusSchema.safeParse(text);
      if (!status.success) return;
      const { state, message } = status.data;
      writeToTerminal(
        encodeStatus(
          state === "idle"
            ? { state }
            : state === "working"
              ? { state, message }
              : { state, message: message ?? "A thread is waiting on you" },
        ),
      );
    }
    if (operation === "open") {
      const link = LinkSchema.safeParse(text);
      if (!link.success) return;
      const url = link.data;
      const fallback = () =>
        openInRexClient(url).catch(() => {
          root.setClipboard(url);
        });
      void (opensInTerminalBrowser(url) ? openInTerminalBrowser(url) : Promise.reject()).catch(
        fallback,
      );
    }
    if (operation === "watch") {
      const projectId = WatchedSchema.safeParse(text);
      if (!projectId.success) return;
      try {
        watch(projectId.data);
      } catch {}
    }
  });
  webContents.once("destroyed", () => watch(null));
}

try {
  main();
} catch (error) {
  process.stderr.write(`claudesaurus projects: ${z.instanceof(Error).parse(error).message}\n`);
  process.exit(1);
}
