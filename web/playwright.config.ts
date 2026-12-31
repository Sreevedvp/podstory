import { defineConfig } from '@playwright/test';
import { allLogStreams } from './e2e/cluster';

// Workers read this file again and inherit the number from the first time.
process.env['PODSTORY_OTHER_STREAMS'] ??= String(allLogStreams());

// These tests need a running server and cluster. deploy/local/test.sh starts both.
export default defineConfig({
  testDir: 'e2e',
  workers: 1,
  timeout: 90_000,
  reporter: 'list',
  projects: [
    { name: 'setup', testMatch: 'setup.ts' },
    { name: 'browser', dependencies: ['setup'] },
  ],
  use: {
    baseURL: process.env['PODSTORY_URL'] ?? 'http://localhost:8080',
    channel: 'chrome',
    screenshot: 'only-on-failure',
    // Lets the browser open the login provider by its name inside the cluster.
    launchOptions: {
      args: process.env['PODSTORY_HOST_RULES']
        ? [`--host-resolver-rules=${process.env['PODSTORY_HOST_RULES']}`]
        : [],
    },
  },
});
