import { expect, test } from '@playwright/test';
import { openLogStreams, pods } from './cluster';
import { giveAccess, signIn } from './users';

test('people see only the namespaces they were given', async ({ page }) => {
  await signIn(page, 'alice');
  await expect(page.locator('a.namespace')).toHaveText([
    /payments\s+[34] h \d+ min of access left/,
    /incidents\s+[12] h \d+ min of access left/,
  ]);
  expect((await page.request.get('/api/namespaces/payments/pods')).status()).toBe(200);
  expect((await page.request.get('/api/namespaces/orders/pods')).status()).toBe(403);

  // The stream asks on its own, so a crafted address does not help either.
  const [pod] = pods('orders', 'worker');
  const answer = await page.evaluate(
    (name) =>
      new Promise((resolve) => {
        const socket = new WebSocket('/api/stream');
        socket.onmessage = (event) => resolve(JSON.parse(event.data));
        socket.onopen = () =>
          socket.send(JSON.stringify({ v: 1, type: 'subscribe', id: 'x', target: { namespace: 'orders', pod: name } }));
      }),
    pod!.name,
  );
  expect(answer).toMatchObject({ type: 'error', code: 'forbidden' });
});

test('an expired grant closes an open log on time', async ({ page, browser }) => {
  const [pod] = pods('orders', 'worker');
  const admin = await (await browser.newContext()).newPage();
  await signIn(admin, 'adam');
  await giveAccess(admin, 'olivia', 'orders', 'viewer', 10);

  await signIn(page, 'olivia', `/logs?ns=orders&log=${pod!.name}/worker`);
  await expect(page.locator('ps-log-viewer .row').first()).toBeVisible();
  await expect(page.locator('ps-log-viewer').getByText('Your access has expired')).toBeVisible({ timeout: 15_000 });
  await expect.poll(openLogStreams, { timeout: 20_000 }).toBe(0);
});

test('an owner gives access, takes it back, and finds both in the audit list', async ({ page, browser }) => {
  const [pod] = pods('payments', 'api');
  await signIn(page, 'olivia', '/access');
  await page.getByLabel('Person').fill('bob@example.com');
  await expect(page.getByLabel('Role')).toHaveCount(0);
  await page.getByRole('button', { name: 'Give access' }).click();
  await expect(page.getByText('bob@example.com can read payments.')).toBeVisible();

  const bob = await (await browser.newContext()).newPage();
  await signIn(bob, 'bob', `/logs?ns=payments&log=${pod!.name}/api`);
  await expect(bob.locator('ps-log-viewer .row').first()).toBeVisible();

  await page.getByRole('button', { name: 'Remove bob@example.com from payments' }).click();
  await page.getByRole('button', { name: 'Confirm removing bob@example.com from payments' }).click();
  await expect(page.getByText('bob@example.com can no longer')).toBeVisible();
  // The plan allows 30 seconds.
  await expect(bob.locator('ps-log-viewer').getByText('Your access was removed')).toBeVisible({ timeout: 30_000 });
  await expect.poll(openLogStreams, { timeout: 20_000 }).toBe(0);

  await page.getByRole('link', { name: 'Audit' }).click();
  const rows = page.locator('tbody tr');
  await expect(rows.nth(0)).toContainText('Removed bob@example.com as a viewer');
  await expect(rows.nth(1)).toContainText(`bob@example.com Opened the log of ${pod!.name} / api`);
  await expect(rows.nth(2)).toContainText('Made bob@example.com a viewer');
});

test('access follows its time range', async ({ page, browser }) => {
  const [pod] = pods('orders', 'worker');
  await signIn(page, 'adam', '/access');
  await page.getByLabel('Person').fill('alice@example.com');
  await page.getByLabel('Namespace').selectOption('orders');
  await page.getByRole('button', { name: '9 to 17 for five days' }).click();
  // Hours that have not begun yet: tomorrow's.
  const local = (days: number, time: string) => {
    const day = new Date(Date.now() + days * 86_400_000);
    return `${day.getFullYear()}-${String(day.getMonth() + 1).padStart(2, '0')}-${String(day.getDate()).padStart(2, '0')}T${time}`;
  };
  await page.getByLabel('From', { exact: true }).fill(local(1, '09:00'));
  await page.getByRole('button', { name: 'Give access' }).click();
  const row = page.locator('tbody tr', { hasText: 'alice@example.com' }).filter({ hasText: 'orders' });
  await expect(row).toContainText('Opens');
  await expect(row).toContainText('Every day 09:00 to 17:00');

  const alice = await (await browser.newContext()).newPage();
  await signIn(alice, 'alice', '/logs?ns=orders');
  await expect(alice.getByRole('heading', { name: 'Your access is closed right now' })).toBeVisible();
  expect((await alice.request.get('/api/namespaces/orders/pods')).status()).toBe(403);
  expect((await alice.request.get(`/api/namespaces/orders/pods/${pod!.name}/story`)).status()).toBe(403);

  await row.getByRole('button', { name: /^Remove/ }).click();
  await row.getByRole('button', { name: /^Confirm/ }).click();
  await expect(row).toHaveCount(0);
});

test('an admin needs a grant to read logs', async ({ page }) => {
  await signIn(page, 'adam');
  await expect(page.getByRole('heading', { name: 'No access yet' })).toBeVisible();
  expect((await page.request.get('/api/namespaces/payments/pods')).status()).toBe(403);
  expect((await page.request.get('/api/audit')).status()).toBe(200);
});
