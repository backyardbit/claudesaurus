import { execFile } from "node:child_process";
import { promisify } from "node:util";

const run = promisify(execFile);
const CLAUDE_HOSTS = new Set(["claude.ai", "www.claude.ai"]);

export function opensInTerminalBrowser(url: string) {
  try {
    const { protocol, hostname } = new URL(url);
    return protocol === "https:" && CLAUDE_HOSTS.has(hostname);
  } catch {
    return false;
  }
}

export async function openInTerminalBrowser(
  url: string,
  launch: (args: string[]) => Promise<void> = async (args) => {
    await run("terminal-browser", args, { timeout: 20_000 });
  },
) {
  try {
    await launch(["new-tab", url]);
  } catch {
    await launch(["open", url, "--split", "right"]);
  }
}
