import { readFileSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { defineConfig } from "vitest/config";
import type { Plugin } from "vite";
import react from "@vitejs/plugin-react";

// Stamps the copied service worker with a per-build token so each deploy ships a
// byte-different sw.js that re-activates and purges older builds' shell caches.
function serviceWorkerVersion(): Plugin {
  const buildId = Date.now().toString(36);
  return {
    name: "gitviewer-service-worker-version",
    apply: "build",
    closeBundle() {
      const swPath = resolve(process.cwd(), "dist/sw.js");
      try {
        const source = readFileSync(swPath, "utf8");
        writeFileSync(swPath, source.replaceAll("__BUILD_ID__", buildId));
      } catch {
        // No sw.js in this build output; nothing to version.
      }
    },
  };
}

export default defineConfig({
  plugins: [react(), serviceWorkerVersion()],
  server: {
    host: "127.0.0.1",
    port: 5173,
    proxy: {
      "/api": "http://127.0.0.1:8080",
    },
  },
  build: {
    outDir: "dist",
    sourcemap: true,
  },
  test: {
    environment: "jsdom",
    setupFiles: "./src/test/setup.ts",
    css: true,
    exclude: ["e2e/**", "node_modules/**", "dist/**"],
  },
});
