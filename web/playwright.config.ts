import { defineConfig } from '@playwright/test';

// These tests need a running server and cluster. deploy/local/test.sh starts both.
export default defineConfig({
  testDir: 'e2e',
  workers: 1,
  timeout: 90_000,
  reporter: 'list',
  use: {
    baseURL: process.env['PODSTORY_URL'] ?? 'http://localhost:8080',
    channel: 'chrome',
    screenshot: 'only-on-failure',
  },
});
