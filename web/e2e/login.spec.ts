import { expect, test } from '@playwright/test';
import { openLogStreams, pods } from './cluster';
import { signIn } from './users';

test('data needs a session', async ({ request }) => {
  for (const path of ['me', 'namespaces', 'namespaces/payments/pods', 'stream', 'nothing']) {
    expect((await request.get(`/api/${path}`)).status(), path).toBe(401);
  }
});

test('signs in through the provider and returns to the same log', async ({ page, context }) => {
  const [pod] = pods('payments', 'api');
  const log = `/logs?ns=payments&log=${pod!.name}/api`;
  await signIn(page, 'alice', log);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(pod!.name);
  await expect(page.locator('ps-log-viewer .row').first()).toBeVisible();

  const session = (await context.cookies()).find((cookie) => cookie.name === 'podstory-session');
  expect(session).toMatchObject({ httpOnly: true, sameSite: 'Lax' });
  expect(await page.evaluate(() => document.cookie)).toBe('');
});

test('signing out closes open logs, in other tabs too', async ({ page, context }) => {
  await expect.poll(openLogStreams, { timeout: 20_000 }).toBe(0);
  const [pod] = pods('payments', 'api');
  await signIn(page, 'alice', `/logs?ns=payments&log=${pod!.name}/api`);
  const other = await context.newPage();
  await other.goto(page.url());
  await expect(other.locator('ps-log-viewer .row').first()).toBeVisible();
  await expect.poll(openLogStreams, { timeout: 20_000 }).toBe(2);

  await page.getByRole('button', { name: 'Sign out' }).click();
  await expect(page.getByRole('link', { name: 'Sign in' })).toBeVisible();
  // The other tab notices by itself, and the log lines leave its screen.
  await expect(other.getByRole('link', { name: 'Sign in' })).toBeVisible({ timeout: 25_000 });
  await expect(other.locator('ps-log-viewer')).toHaveCount(0);
  await expect.poll(openLogStreams, { timeout: 20_000 }).toBe(0);
});
