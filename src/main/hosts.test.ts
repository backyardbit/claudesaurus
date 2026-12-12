import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { afterEach, expect, test } from "vitest";
import {
  createHostPreparer,
  FIRST_REMOTE_VERSION,
  releaseChannel,
  requiredVersion,
  sshArgs,
  sshTarget,
} from "./hosts";

const PATH = process.env.PATH;
const folders: string[] = [];

afterEach(() => {
  process.env.PATH = PATH;
  for (const folder of folders.splice(0)) fs.rmSync(folder, { recursive: true, force: true });
});

test("another machine must run at least this chat's version, and one that has remote subagents", () => {
  expect(requiredVersion("0.14.0")).toBe(FIRST_REMOTE_VERSION);
  expect(requiredVersion("0.20.3")).toBe("0.20.3");
});

test("Rex updates another machine from the channel this one runs", () => {
  expect(releaseChannel("rex 1.0.1-preview.1")).toBe("preview");
  expect(releaseChannel("rex 0.1.0-snapshot.2506")).toBe("snapshot");
  expect(releaseChannel("rex 1.2.0")).toBe("stable");
});

test("a host's ssh address comes from its Rex endpoint", () => {
  expect(sshTarget("https://odyssey.tail01a02e.ts.net:7297")).toBe(
    "ssh://odyssey.tail01a02e.ts.net",
  );
  expect(sshTarget("ssh://me@box:2222")).toBe("ssh://me@box:2222");
  expect(sshTarget("unix:///tmp/rex.sock")).toBeNull();
});

function fakeRex(revisionAfterInstall: number, packaged = false, restarts = false) {
  const bin = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-rex-"));
  folders.push(bin);
  fs.writeFileSync(
    path.join(bin, "rex"),
    `#!/bin/sh
dir=$(dirname "$0")
case "$*" in
  *"server status"*) r=16
    if [ -f "$dir/installed" ] && { ! ${restarts} || [ -f "$dir/restarted" ]; }; then r=${revisionAfterInstall}; fi
    echo "{\\"api_revision\\": $r}" ;;
  "hosts --json") echo '{"hosts":[{"host":{"label":"odyssey","endpoints":["https://odyssey.ts.net:7297"]}}]}' ;;
  version) echo "rex 1.0.1-preview.1" ;;
  *--package*) echo "$*" > "$dir/installed" ;;
  "server install"*) if ${packaged}; then
      echo "+ ssh odyssey.ts.net sh -c 'printf os'" >&2
      echo "Error: odyssey.ts.net already has the Rex package (/usr/bin/rex). Pass --package to update it" >&2
      exit 1
    fi
    echo "$*" > "$dir/installed" ;;
  *) exit 9 ;;
esac
`,
    { mode: 0o755 },
  );
  fs.writeFileSync(path.join(bin, "ssh"), `#!/bin/sh\necho "$@" > "$(dirname "$0")/restarted"\n`, {
    mode: 0o755,
  });
  process.env.PATH = `${bin}:${PATH}`;
  return bin;
}

test("an old Rex on the host is updated over ssh from this machine's channel, once", async () => {
  const bin = fakeRex(31);
  const hosts = createHostPreparer({ ownVersion: "0.15.0", checkScript: "/nowhere" });
  await expect(hosts.rex("odyssey")).resolves.toContain("updated it");
  expect(fs.readFileSync(path.join(bin, "installed"), "utf8").trim()).toBe(
    "server install ssh://odyssey.ts.net --channel preview --yes",
  );
  fs.rmSync(path.join(bin, "installed"));
  await expect(hosts.rex("odyssey")).resolves.toContain("updated it");
  expect(fs.existsSync(path.join(bin, "installed"))).toBe(false);
});

test("a Rex that is new enough is left alone", async () => {
  const bin = fakeRex(31);
  fs.writeFileSync(path.join(bin, "installed"), "before");
  const hosts = createHostPreparer({ ownVersion: "0.15.0", checkScript: "/nowhere" });
  await expect(hosts.rex("odyssey")).resolves.toBeNull();
  expect(fs.readFileSync(path.join(bin, "installed"), "utf8")).toBe("before");
});

test("a host that cannot be reached says so, and is tried again next time", async () => {
  const bin = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-rex-"));
  folders.push(bin);
  fs.writeFileSync(
    path.join(bin, "rex"),
    "#!/bin/sh\necho 'Error: no route to odyssey' >&2\nexit 1\n",
    {
      mode: 0o755,
    },
  );
  process.env.PATH = `${bin}:${PATH}`;
  const hosts = createHostPreparer({ ownVersion: "0.15.0", checkScript: "/nowhere" });
  await expect(hosts.rex("odyssey")).rejects.toThrow(
    "Rex cannot reach odyssey: no route to odyssey",
  );
  fakeRex(31);
  await expect(hosts.rex("odyssey")).resolves.toContain("updated it");
});

test("a host with Rex's system package is updated through that package", async () => {
  const bin = fakeRex(31, true);
  const hosts = createHostPreparer({ ownVersion: "0.15.0", checkScript: "/nowhere" });
  await expect(hosts.rex("odyssey")).resolves.toContain("updated it");
  expect(fs.readFileSync(path.join(bin, "installed"), "utf8").trim()).toBe(
    "server install ssh://odyssey.ts.net --channel preview --yes --package",
  );
});

test("a failed update gives Rex's own error, not the commands it ran", async () => {
  const bin = fakeRex(16);
  fs.writeFileSync(
    path.join(bin, "rex"),
    fs.readFileSync(path.join(bin, "rex"), "utf8").replace(
      '"server install"*)',
      `"server install"*) echo "+ ssh box true" >&2; echo "Error: sudo needs a password" >&2; exit 1 ;;
  never)`,
    ),
  );
  const hosts = createHostPreparer({ ownVersion: "0.15.0", checkScript: "/nowhere" });
  await expect(hosts.rex("odyssey")).rejects.toThrow(
    /updating it over ssh:\/\/odyssey\.ts\.net failed: sudo needs a password$/,
  );
});

test("a server still running the old Rex after the update is restarted over ssh", async () => {
  const bin = fakeRex(31, true, true);
  const hosts = createHostPreparer({ ownVersion: "0.15.0", checkScript: "/nowhere" });
  await expect(hosts.rex("odyssey")).resolves.toContain("updated it");
  expect(fs.readFileSync(path.join(bin, "restarted"), "utf8")).toContain(
    '-o BatchMode=yes odyssey.ts.net sh -c \'PATH="$HOME/.local/bin:$PATH"; rex server stop;',
  );
});

test("a server that came back on the new Rex by itself is not restarted", async () => {
  const bin = fakeRex(31);
  const hosts = createHostPreparer({ ownVersion: "0.15.0", checkScript: "/nowhere" });
  await hosts.rex("odyssey");
  expect(fs.existsSync(path.join(bin, "restarted"))).toBe(false);
});

test("ssh reaches the host as its Rex address names it", () => {
  expect(sshArgs("ssh://odyssey.ts.net")).toEqual(["-o", "BatchMode=yes", "odyssey.ts.net"]);
  expect(sshArgs("ssh://me@box:2222")).toEqual(["-o", "BatchMode=yes", "-p", "2222", "me@box"]);
});
