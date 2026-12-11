import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

export default defineConfig({
  root: "src/projects",
  base: "./",
  plugins: [react()],
  build: {
    outDir: "../../dist/projects",
    emptyOutDir: true,
    chunkSizeWarningLimit: 4000,
  },
});
