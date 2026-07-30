import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";
import { defineConfig, devices } from "@playwright/test";

const webDirectory = path.dirname(fileURLToPath(import.meta.url));
const projectDirectory = path.resolve(webDirectory, "..");
const port = Number(process.env.GITVIEWER_E2E_PORT ?? "7411");
const baseURL = `http://127.0.0.1:${port}`;

export default defineConfig({
  testDir: "./e2e",
  outputDir: "../test-results/playwright",
  fullyParallel: false,
  workers: 1,
  // Bounded per-test retries in CI. A test that only passes on retry is marked
  // "flaky" in the report rather than silently counted as a clean pass.
  retries: process.env.CI ? 1 : 0,
  timeout: 45_000,
  expect: {
    timeout: 20_000,
  },
  reporter: process.env.CI ? [["list"], ["html", { open: "never" }]] : "list",
  use: {
    baseURL,
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    video: "retain-on-failure",
  },
  webServer: {
    command: "./scripts/run-e2e-server.sh",
    cwd: projectDirectory,
    url: `${baseURL}/api/v1/health`,
    reuseExistingServer: !process.env.CI,
    timeout: 120_000,
    stdout: "pipe",
    stderr: "pipe",
  },
  projects: [
    {
      name: "chromium",
      use: { ...devices["Desktop Chrome"] },
    },
  ],
});
