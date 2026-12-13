import { build as esbuild } from "esbuild";
import { build as vite } from "vite";

const node = {
  bundle: true,
  platform: "node",
  format: "cjs",
  target: "node22",
  sourcemap: true,
  logLevel: "info",
};

await esbuild({
  ...node,
  entryPoints: ["src/main/main.ts"],
  outfile: "dist/main.cjs",
  external: ["electron", "@zenbu-labs/pixel", "@agentclientprotocol/claude-agent-acp"],
});

await esbuild({
  ...node,
  entryPoints: ["src/main/prViewer.ts"],
  outfile: "dist/pr.cjs",
  external: ["electron", "@zenbu-labs/pixel"],
});

await esbuild({
  ...node,
  entryPoints: ["src/main/projectsViewer.ts"],
  outfile: "dist/projects.cjs",
  external: ["electron", "@zenbu-labs/pixel"],
});

await esbuild({
  ...node,
  entryPoints: ["src/main/mcpServer.ts"],
  outfile: "dist/mcp.cjs",
});

await esbuild({
  ...node,
  entryPoints: ["src/main/hostCheck.ts"],
  outfile: "dist/host-check.cjs",
});

await esbuild({
  ...node,
  entryPoints: ["src/preload/preload.ts"],
  outfile: "dist/preload.cjs",
  external: ["electron"],
});

await esbuild({ ...node, entryPoints: ["src/main/rexCursor.ts"], outfile: "dist/rexCursor.cjs" });

await vite();
await vite({ configFile: "vite.pr.config.mts" });
await vite({ configFile: "vite.projects.config.mts" });
