import { defineConfig } from '@playwright/test'

export default defineConfig({
  testDir: './tests',
  timeout: 90_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [['list']],
  globalSetup: './support/global-setup.mjs',
  globalTeardown: './support/global-teardown.mjs',
  use: {
    baseURL: 'http://127.0.0.1:18197',
    headless: true,
    channel: 'chrome',
    viewport: { width: 1440, height: 900 },
    actionTimeout: 15_000,
    navigationTimeout: 20_000,
    // Screenshots/video/trace are intentionally disabled: visual verification is text/DOM based.
    screenshot: 'off',
    video: 'off',
    trace: 'off',
  },
})
