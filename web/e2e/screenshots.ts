import { mkdirSync } from 'node:fs';
import { chromium, type Page } from '@playwright/test';

// Takes the pictures in docs/screenshots from a running server:
//   PODSTORY_URL=http://127.0.0.1:8089 node e2e/screenshots.ts [name...]
const url = process.env['PODSTORY_URL'] ?? 'http://localhost:8080';
const folder = new URL('../../docs/screenshots/', import.meta.url).pathname;
const only = process.argv.slice(2);

const desktop = { viewport: { width: 1360, height: 850 }, deviceScaleFactor: 2 } as const;
const phone = { viewport: { width: 390, height: 844 }, deviceScaleFactor: 3 } as const;

async function openLog(page: Page, container = 'api') {
  await page.goto(`${url}/logs?ns=payments`);
  await page.locator('.container').getByRole('button', { name: container, exact: true }).first().click();
  await page.locator('ps-log-viewer .row').nth(20).waitFor();
}

async function openAll(page: Page) {
  await page.goto(`${url}/logs?ns=payments`);
  await page.getByRole('button', { name: 'Open all api pods' }).click();
  await page.locator('ps-log-viewer .row').nth(20).waitFor();
}

type Shot = [name: string, options: object, steps: (page: Page) => Promise<unknown>];

const shots: Shot[] = [
  ['04-live-logs-light', { ...desktop, colorScheme: 'light' }, (page) => openLog(page)],
  ['04-live-logs-dark', { ...desktop, colorScheme: 'dark' }, (page) => openLog(page)],
  ['04-live-logs-phone', { ...phone, colorScheme: 'light' }, (page) => openLog(page)],
  ['04-search', { ...desktop, colorScheme: 'light' }, async (page) => {
    await openLog(page);
    await page.getByRole('searchbox', { name: 'Search logs' }).fill('declined');
    await page.waitForTimeout(200);
    await page.keyboard.press('Shift+Enter');
  }],
  ['04-line-details', { ...desktop, colorScheme: 'dark' }, async (page) => {
    await openLog(page);
    await page.locator('ps-log-viewer .row', { hasText: 'payment accepted' }).nth(8).click();
  }],
  ['04-many-pods-together-light', { ...desktop, colorScheme: 'light' }, (page) => openAll(page)],
  ['04-many-pods-together-dark', { ...desktop, colorScheme: 'dark' }, (page) => openAll(page)],
  ['04-many-pods-side-by-side', { ...desktop, colorScheme: 'light' }, async (page) => {
    await openAll(page);
    await page.getByRole('button', { name: 'Side by side' }).click();
    await page.locator('ps-log-viewer .row').nth(30).waitFor();
  }],
  ['04-pick-a-container', { ...desktop, colorScheme: 'light' }, (page) => page.goto(`${url}/logs?ns=payments`)],
];

mkdirSync(folder, { recursive: true });
const browser = await chromium.launch({ channel: 'chrome' });
for (const [name, options, steps] of shots) {
  if (only.length > 0 && !only.some((part) => name.includes(part))) continue;
  const page = await browser.newPage(options);
  await steps(page);
  await page.waitForTimeout(600);
  await page.screenshot({ path: `${folder}${name}.png` });
  await page.close();
  console.log(name);
}
await browser.close();
