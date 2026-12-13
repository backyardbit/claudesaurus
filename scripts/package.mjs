import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import fs from "node:fs";
import path from "node:path";

const { version } = JSON.parse(fs.readFileSync("package.json", "utf8"));
const name = `claudesaurus-${version}`;
const archive = path.join("release", `${name}.tar.gz`);
const contents = [
  "package.json",
  "pnpm-lock.yaml",
  "scripts/native.py",
  "scripts/rex_forward.py",
  "native/boot.py",
  "test/fixtures/hello.jsonl",
  "test/fixtures/blue.mp4",
  "docs/native.md",
  "bin",
  "rex",
  ...[
    "host.cjs",
    "host-check.cjs",
    "mcp.cjs",
    "theme.cjs",
    "updater.cjs",
    "pr.cjs",
    "projects.cjs",
    "ui",
    "pr",
    "projects",
  ].map((name) => `dist/native/${name}`),
  ...(process.platform === "darwin" ? ["dist/native/Claudesaurus"] : []),
  "README.md",
  "LICENSE",
];

execFileSync("node", ["scripts/build.mjs", "--universal"], { stdio: "inherit" });
fs.mkdirSync("release", { recursive: true });
const gnu = execFileSync("tar", ["--version"], { encoding: "utf8" }).includes("GNU");
const prefix = gnu ? ["--transform", `s,^,${name}/,`] : ["-s", `,^,${name}/,`];
execFileSync("tar", [...prefix, "-czf", archive, ...contents], {
  env: { ...process.env, COPYFILE_DISABLE: "1" },
  stdio: "inherit",
});

const sha256 = createHash("sha256").update(fs.readFileSync(archive)).digest("hex");
const url =
  process.env.FORMULA_URL ??
  `https://github.com/backyardbit/claudesaurus/releases/download/v${version}/${name}.tar.gz`;
const formula = fs
  .readFileSync("packaging/claudesaurus.rb", "utf8")
  .replace("@URL@", url)
  .replace("@SHA256@", sha256);
fs.writeFileSync("release/claudesaurus.rb", formula);

console.log(`${archive}\nsha256 ${sha256}\nrelease/claudesaurus.rb`);
