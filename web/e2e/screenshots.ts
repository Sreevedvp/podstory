import { mkdirSync } from 'node:fs';
import { chromium, type Page } from '@playwright/test';
import { signIn, type User } from './users.ts';

// Takes the pictures in docs/screenshots from a running server:
//   PODSTORY_URL=http://127.0.0.1:8089 node e2e/screenshots.ts [name...]
const url = process.env['PODSTORY_URL'] ?? 'http://localhost:8080';
const folder = new URL('../../docs/screenshots/', import.meta.url).pathname;
const only = process.argv.slice(2);

const desktop = { viewport: { width: 1360, height: 850 }, deviceScaleFactor: 2 } as const;
const phone = { viewport: { width: 390, height: 844 }, deviceScaleFactor: 3 } as const;

async function openLog(page: Page, container = 'api') {
  await page.goto(`${url}/logs?ns=payments`);
  if (container === 'api') await page.locator('.pod .open').first().click();
  else await page.locator('.container .open', { hasText: container }).first().click();
  // A phone shows only a few lines.
  await page.locator('ps-log-viewer .row').nth(8).waitFor();
}

async function openAll(page: Page) {
  await page.goto(`${url}/logs?ns=payments`);
  await page.getByRole('button', { name: 'Open all api pods' }).click();
  await page.locator('ps-log-viewer .row').nth(20).waitFor();
}

async function openStory(page: Page, pod: string, container: string) {
  await page.goto(`${url}/logs?ns=incidents&log=${pod}/${container}&ask=why-did-it-crash`);
  await page.locator('ps-crash-story').waitFor();
}

async function openPage(page: Page, path: string) {
  await page.goto(`${url}/${path}`);
  await page.locator('tbody tr').first().waitFor();
}

type Shot = [name: string, options: object, steps: (page: Page) => Promise<unknown>, user?: User];

const signedOut: Shot[] = [
  ['05-sign-in-light', { ...desktop, colorScheme: 'light' }, (page) => page.goto(`${url}/sign-in`)],
  ['05-sign-in-dark', { ...desktop, colorScheme: 'dark' }, (page) => page.goto(`${url}/sign-in`)],
  ['05-dex', { ...desktop, colorScheme: 'light' }, async (page) => {
    await page.goto(`${url}/sign-in`);
    await page.getByRole('link', { name: 'Sign in' }).click();
    await page.getByRole('textbox', { name: 'email address' }).fill('alice@example.com');
  }],
];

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
  ['06-access-owner-light', { ...desktop, colorScheme: 'light' }, (page) => openPage(page, 'access'), 'olivia'],
  ['06-access-admin-dark', { ...desktop, colorScheme: 'dark' }, (page) => openPage(page, 'access'), 'adam'],
  ['06-access-too-long', { ...desktop, colorScheme: 'light' }, async (page) => {
    await openPage(page, 'access');
    await page.getByLabel('Person').fill('bob@example.com');
    await page.getByRole('button', { name: 'No end' }).click();
    await page.getByRole('button', { name: 'Give access' }).click();
  }, 'olivia'],
  ['06-access-time-range', { ...desktop, colorScheme: 'light' }, async (page) => {
    await openPage(page, 'access');
    await page.getByLabel('Person').fill('bob@example.com');
    await page.getByRole('button', { name: '9 to 17 for five days' }).click();
  }, 'adam'],
  ['06-audit-light', { ...desktop, colorScheme: 'light' }, (page) => openPage(page, 'audit'), 'adam'],
  ['06-audit-dark', { ...desktop, colorScheme: 'dark' }, (page) => openPage(page, 'audit'), 'olivia'],
  ['06-no-access', { ...desktop, colorScheme: 'light' }, (page) => page.goto(`${url}/logs`), 'adam'],
  ...(
    [
      ['out-of-memory', 'report'],
      ['stuck-app', 'app'],
      ['bad-password', 'orders'],
      ['image-typo', 'web'],
      ['no-room', 'model'],
    ] as const
  ).map(
    ([pod, container]): Shot => [
      `07-story-${pod}`,
      { ...desktop, colorScheme: 'light' },
      (page) => openStory(page, pod, container),
    ],
  ),
  ['07-story-dark', { ...desktop, colorScheme: 'dark' }, (page) => openStory(page, 'bad-password', 'orders')],
  ['07-story-phone', { ...phone, colorScheme: 'light' }, (page) => openStory(page, 'out-of-memory', 'report')],
  ['07-namespace-overview', { ...desktop, colorScheme: 'light' }, async (page) => {
    await page.goto(`${url}/logs?ns=incidents`);
    await page.locator('tbody tr').first().waitFor();
  }],
  ['07-masked-secrets', { ...desktop, colorScheme: 'dark' }, async (page) => {
    await page.goto(`${url}/logs?ns=incidents&log=bad-password/orders&ask=logs-before-the-crash`);
    await page.locator('ps-log-lines .row').first().waitFor();
  }],
  ['08-hundreds-of-pods', { ...desktop, colorScheme: 'light' }, async (page) => {
    // Invented pods, because a laptop cannot run this many.
    const services = ['cart', 'checkout', 'catalog', 'email', 'fraud-check', 'gateway', 'inventory', 'invoices', 'ledger', 'notifications', 'pricing', 'profile', 'recommendations', 'refunds', 'reports', 'search', 'sessions', 'shipping', 'tax', 'webhooks'];
    const letters = 'bcdfghjklm';
    const list = services.flatMap((service, s) =>
      Array.from({ length: 20 }, (_, i) => {
        const broken = (service === 'refunds' && i < 2) || (service === 'search' && i === 7);
        return {
          namespace: 'payments', container: service, node: `worker-${(i % 9) + 1}`, restarts: broken ? 6 : 0, ready: !broken,
          pod: `${service}-6f8d9c7b5${s % 10}-${letters[i % 10]}${letters[(i * 3 + s) % 10]}x${i % 10}${letters[Math.floor(i / 10)]}`,
          state: broken ? 'waiting' : 'running', ...(broken ? { reason: 'CrashLoopBackOff' } : {}),
        };
      }),
    );
    await page.route('**/api/namespaces/payments/pods', (route) => route.fulfill({ json: list }));
    await page.route('**/presets/unhealthy-pods', (route) => route.fulfill({ json: { pods: list.filter((c) => !c.ready) } }));
    await page.goto(`${url}/logs?ns=payments`);
    await page.locator('.workload').first().waitFor();
  }],
  ['08-sidebar-hidden', { ...desktop, colorScheme: 'light' }, async (page) => {
    await openAll(page);
    await page.getByRole('button', { name: 'Hide sidebar' }).click();
  }],
  ['04-pick-a-container', { ...desktop, colorScheme: 'light' }, (page) => page.goto(`${url}/logs?ns=payments`)],
];

mkdirSync(folder, { recursive: true });
const browser = await chromium.launch({ channel: 'chrome' });
const states = new Map<User, object>();
for (const user of ['alice', 'olivia', 'adam'] satisfies User[]) {
  const page = await browser.newPage();
  await signIn(page, user, `${url}/logs`);
  states.set(user, await page.context().storageState());
  await page.close();
}

for (const [name, options, steps] of [
  ...signedOut,
  ...shots.map(([name, options, steps, user = 'alice']): Shot => [
    name,
    { storageState: states.get(user), ...options },
    steps,
  ]),
]) {
  if (only.length > 0 && !only.some((part) => name.includes(part))) continue;
  const page = await browser.newPage(options);
  await steps(page);
  await page.waitForTimeout(600);
  await page.screenshot({ path: `${folder}${name}.png` });
  await page.close();
  console.log(name);
}
await browser.close();
