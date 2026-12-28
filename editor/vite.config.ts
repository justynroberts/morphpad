/// <reference types="vitest" />
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// The built editor is embedded in the Go binary, so paths are relative and
// the output is committed. In dev, API calls go to a running daemon.
export default defineConfig({
  plugins: [react()],
  base: "./",
  build: { outDir: "dist", emptyOutDir: true, assetsInlineLimit: 0 },
  server: { port: 5391, proxy: { "/api": "http://127.0.0.1:7792", "/icons": "http://127.0.0.1:7792" } },
  test: { globals: true, environment: "jsdom", setupFiles: ["./src/test-setup.ts"], css: false },
});
