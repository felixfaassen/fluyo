import { defineConfig, devices } from "@playwright/test";

// One browser test against the built app (vite preview) with the API stubbed in the browser.
// E2E_PORT picks the preview port (make web-e2e sets a free one, so gates in several worktrees run
// side by side); a busy port fails the run instead of testing another checkout's server.
// --bypass-lock: Vite refuses a second preview of the same project, and the test's own server on
// its own port may run next to one someone left open.
const port = process.env.E2E_PORT ?? "4173";
const origin = `http://127.0.0.1:${port}`;

export default defineConfig({
  testDir: "e2e",
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? "github" : "list",
  use: { baseURL: origin, trace: "retain-on-failure" },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
  webServer: {
    command: `npx vite preview --host 127.0.0.1 --port ${port} --strictPort --bypass-lock`,
    url: origin,
    reuseExistingServer: false,
  },
});
