import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { afterEach, expect, test } from "vitest";
import { openLink, remoteSockets } from "./links";

const PATH = process.env.PATH;
const folders: string[] = [];

afterEach(() => {
  process.env.PATH = PATH;
  for (const folder of folders.splice(0)) fs.rmSync(folder, { recursive: true, force: true });
});

function fakeRex(script: string) {
  const bin = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-rex-"));
  folders.push(bin);
  fs.writeFileSync(path.join(bin, "rex"), `#!/bin/sh\n${script}\n`, { mode: 0o755 });
  process.env.PATH = `${bin}:${PATH}`;
  return bin;
}

const options = (localChat: string) => ({
  host: "odyssey",
  session: "session:1",
  key: "ab12",
  parentSocket: "/tmp/parent.sock",
  localChat,
});

test("a link forwards the parent's socket there and the child's socket here, on that host", async () => {
  const bin = fakeRex(
    `echo "$@" > "$(dirname "$0")/args"; : > "$(dirname "$0")/link.sock"; sleep 5`,
  );
  const localChat = path.join(bin, "link.sock");
  const link = await openLink(options(localChat));
  const sockets = remoteSockets("ab12");
  expect(fs.readFileSync(path.join(bin, "args"), "utf8").trim()).toBe(
    `-S odyssey forward new -s session:1 -R ${sockets.parent}:/tmp/parent.sock -L ${localChat}:${sockets.chat}`,
  );
  link.close();
  expect(fs.existsSync(localChat)).toBe(false);
});

test("a link that Rex refuses says why", async () => {
  const bin = fakeRex(
    `echo "Error: the server is too old to forward Unix sockets on its side" >&2; exit 1`,
  );
  await expect(openLink(options(path.join(bin, "link.sock")))).rejects.toThrow(
    "Rex could not link this chat to odyssey: the server is too old to forward Unix sockets on its side",
  );
});
