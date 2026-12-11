import path from "node:path";
import { z } from "zod";
import { PROJECTS_CHANNEL, PROJECTS_METHODS } from "../shared/projects";
import { startDebugCapture } from "./debug";
import { openPage } from "./page";
import { createProjectsClient } from "./projects/api";
import { readClaudeSignIn } from "./projects/signIn";

const MethodSchema = z.enum(PROJECTS_METHODS);

function main() {
  const close = () => root.stop();
  const { root, view } = openPage({
    name: "Claude Projects",
    html: path.join("projects", "index.html"),
    onQuit: close,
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
    if (operation !== "call") throw new Error(`No such request: ${operation}`);
    const method = MethodSchema.parse(args[0]);
    // SAFETY: the page's preload sends each method its own input type, and the client checks
    // every project and thread id in it before it reaches a URL.
    return client[method](args[1] as never);
  });

  webContents.ipc.on(PROJECTS_CHANNEL, (event, operation: string, text) => {
    if (event.senderFrame !== webContents.mainFrame) return;
    if (operation === "copy") root.setClipboard(z.string().parse(text));
    if (operation === "quit") close();
  });
}

try {
  main();
} catch (error) {
  process.stderr.write(`claudesaurus projects: ${z.instanceof(Error).parse(error).message}\n`);
  process.exit(1);
}
