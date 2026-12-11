import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { pathToFileURL } from "node:url";

const FONT = /^AnthropicSans-Romans.*\.ttf$/;

export function claudeIconFontUrl(): string | null {
  const apps = ["/Applications", path.join(os.homedir(), "Applications")];
  for (const folder of apps) {
    const fonts = path.join(folder, "Claude.app", "Contents", "Resources", "fonts");
    try {
      const file = fs.readdirSync(fonts).find((name) => FONT.test(name));
      if (file) return pathToFileURL(path.join(fonts, file)).href;
    } catch {}
  }
  return null;
}
