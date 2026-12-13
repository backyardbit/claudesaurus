import { execFileSync } from "node:child_process";
import { readdirSync } from "node:fs";
import path from "node:path";
import { build } from "esbuild";
import { build as vite } from "vite";

const out = path.resolve("dist/native");
await build({
  platform: "node",
  target: "node22",
  format: "cjs",
  bundle: true,
  minify: true,
  entryPoints: {
    projects: "src/main/projectsViewer.ts",
    pr: "src/main/prViewer.ts",
    updater: "src/main/updater.ts",
    theme: "src/main/theme.ts",
    host: "src/main/main.ts",
    mcp: "src/main/mcpServer.ts",
    "host-check": "src/main/hostCheck.ts",
  },
  outdir: out,
  outExtension: { ".js": ".cjs" },
  external: ["@agentclientprotocol/claude-agent-acp"],
});
await vite({ build: { outDir: path.join(out, "ui"), target: "safari17" }, logLevel: "warn" });
await vite({
  configFile: "vite.pr.config.mts",
  build: { outDir: path.join(out, "pr"), target: "safari17" },
  logLevel: "warn",
});
await vite({
  configFile: "vite.projects.config.mts",
  build: { outDir: path.join(out, "projects"), target: "safari17" },
  logLevel: "warn",
});
if (process.platform !== "darwin") process.exit(0);
const sources = readdirSync("native/mac")
  .filter((file) => file.endsWith(".swift"))
  .map((file) => path.join("native/mac", file));
const targets = process.argv.includes("--universal")
  ? ["arm64", "x86_64"]
  : [process.arch === "arm64" ? "arm64" : "x86_64"];
for (const arch of targets)
  execFileSync(
    "swiftc",
    [
      "-O",
      "-target",
      `${arch}-apple-macos14.0`,
      "-import-objc-header",
      "native/mac/Transport.h",
      ...sources,
      "-o",
      path.join(out, `Claudesaurus-${arch}`),
    ],
    {
      stdio: "inherit",
    },
  );

execFileSync("lipo", [
  "-create",
  ...targets.map((arch) => path.join(out, `Claudesaurus-${arch}`)),
  "-output",
  path.join(out, "Claudesaurus"),
]);
execFileSync("codesign", ["--force", "--sign", "-", path.join(out, "Claudesaurus")]);
