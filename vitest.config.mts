import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

export default defineConfig({
  resolve: { alias: { "~": fileURLToPath(new URL("./src/pr", import.meta.url)) } },
  test: { include: ["src/**/*.test.ts"] },
});
