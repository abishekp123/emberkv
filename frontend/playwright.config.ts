import { defineConfig } from "@playwright/test";
export default defineConfig({
  testDir: "./e2e",
  fullyParallel: false,
  workers: 1,
  timeout: 30000,
  use: {
    baseURL: "http://127.0.0.1:8097",
    viewport: { width: 1440, height: 900 },
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },
  webServer: {
    command: "../scripts/studio-e2e.sh",
    url: "http://127.0.0.1:8097/api/stats",
    reuseExistingServer: false,
    timeout: 60000,
  },
  reporter: [["list"]],
});
