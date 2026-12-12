import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { afterEach, expect, test } from "vitest";
import {
  createHostPreparer,
  FIRST_REMOTE_VERSION,
  releaseChannel,
  requiredVersion,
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

function fakeRex(revisionAfterInstall: number) {
  const bin = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-rex-"));
  folders.push(bin);
  fs.writeFileSync(
    path.join(bin, "rex"),
    `#!/bin/sh
dir=$(dirname "$0")
case "$*" in
  *"server status"*) if [ -f "$dir/installed" ]; then r=${revisionAfterInstall}; else r=16; fi
    echo "{\\"api_revision\\": $r}" ;;
  "hosts --json") echo '{"hosts":[{"host":{"label":"odyssey","endpoints":["https://odyssey.ts.net:7297"]}}]}' ;;
  version) echo "rex 1.0.1-preview.1" ;;
  "server install"*) echo "$*" > "$dir/installed" ;;
  *) exit 9 ;;
esac
`,
    { mode: 0o755 },
  );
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
