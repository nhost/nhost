import { defineConfig } from '@playwright/test';

const executablePath =
  process.env.DOCS_SCREENSHOT_CHROMIUM_EXECUTABLE ??
  process.env.QUICKSTART_CHROMIUM_EXECUTABLE;

export default defineConfig({
  testDir: '.',
  testMatch: '**/*.capture.ts',
  outputDir: '../../test-results/docs-screenshots',
  workers: 1,
  retries: 0,
  timeout: 120_000,
  reporter: 'list',
  use: {
    actionTimeout: 10_000,
    browserName: 'chromium',
    channel: 'chromium',
    launchOptions: { executablePath, args: ['--disable-gpu'] },
    viewport: { width: 1440, height: 900 },
    deviceScaleFactor: 1,
    colorScheme: 'dark',
    locale: 'en-US',
    timezoneId: 'UTC',
    trace: 'retain-on-failure',
  },
});
