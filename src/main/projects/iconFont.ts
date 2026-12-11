import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { pathToFileURL } from "node:url";

const FONT_IN_APP = path.join(
  "Claude.app",
  "Contents",
  "Resources",
  "app.asar",
  "resources",
  "frame",
  "shell",
  "fonts",
  "anthropicons-variable.woff2",
);

export function claudeIconFontUrl(): string | null {
  for (const folder of ["/Applications", path.join(os.homedir(), "Applications")]) {
    const file = path.join(folder, FONT_IN_APP);
    try {
      if (fs.existsSync(file)) return pathToFileURL(file).href;
    } catch {}
  }
  return null;
}
