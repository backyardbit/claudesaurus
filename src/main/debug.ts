import fs from "node:fs";
import path from "node:path";
import type { Root } from "@zenbu-labs/pixel";
import type { WebContents } from "@zenbu-labs/pixel/electron";
import type { MainMessage } from "../shared/protocol";

export function startDebugCapture(
  directory: string,
  contents: WebContents,
  root: Root,
  profile = false,
) {
  fs.mkdirSync(directory, { recursive: true });
  const log = path.join(directory, "messages.jsonl");
  fs.writeFileSync(log, "");
  const note = <Fact>(label: string, value: Fact) =>
    fs.appendFileSync(
      path.join(directory, "notes.jsonl"),
      `${JSON.stringify({ [label]: value })}\n`,
    );

  const captureTimer = setInterval(async () => {
    try {
      const image = await contents.capturePage();
      fs.writeFileSync(path.join(directory, "page.png"), image.toPNG());
    } catch (error) {
      fs.appendFileSync(log, `${JSON.stringify({ captureError: String(error) })}\n`);
    }
  }, 2000);
  const statsTimer = setInterval(
    () => note("stats", { at: Date.now(), ...root.surfaceStats() }),
    1000,
  );

  if (profile) {
    root.setLogFile(path.join(directory, "engine.log"));
    let profiling = false;
    process.on("SIGUSR2", async () => {
      profiling = !profiling;
      if (profiling) root.startProfile();
      else note("profile", await root.stopProfile());
    });
  }

  return {
    note,
    record: (message: MainMessage) => fs.appendFileSync(log, `${JSON.stringify(message)}\n`),
    stop() {
      clearInterval(captureTimer);
      clearInterval(statsTimer);
    },
  };
}
