import { defineConfig } from "@playwright/test";

const baseURL = process.env.POKETTO_E2E_URL;
if (
  !baseURL ||
  !/^http:\/\/127\.0\.0\.1:[1-9]\d{0,4}$/.test(baseURL) ||
  Number(new URL(baseURL).port) < 1
) {
  throw new Error(
    "Set POKETTO_E2E_URL to the disposable Go server at http://127.0.0.1:PORT",
  );
}

export default defineConfig({
  testDir: "./e2e",
  forbidOnly: true,
  workers: 1,
  retries: 0,
  preserveOutput: "never",
  timeout: 45_000,
  expect: { timeout: 8_000 },
  reporter: "list",
  use: {
    baseURL,
    browserName: "chromium",
    channel:
      process.env.POKETTO_E2E_CHANNEL === "chrome" ? "chrome" : undefined,
    locale: "zh-CN",
    serviceWorkers: "block",
    // One test creates a disposable agent key. Never retain screenshots or traces of it.
    trace: "off",
    screenshot: "off",
    video: "off",
  },
  projects: [320, 390, 1440].map((width) => ({
    name: "chromium-" + width,
    use: {
      viewport: { width, height: width === 320 ? 640 : 900 },
      hasTouch: width < 760,
      isMobile: width < 760,
    },
  })),
});
