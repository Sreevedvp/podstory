import { expect, test } from '@playwright/test';
import { openLogStreams, pods } from './cluster';
import { signIn } from './users';

test.beforeEach(({ page }) => signIn(page, 'alice'));

test('shows live logs from every node', async ({ page }) => {
  const api = pods('payments', 'api');
  expect(new Set(api.map((pod) => pod.node)).size).toBeGreaterThanOrEqual(2);
  for (const pod of api) {
    await page.goto(`/logs?ns=payments&log=${pod.name}/api`);
    const viewer = page.locator('ps-log-viewer');
    await expect(viewer.getByText('Live', { exact: true })).toBeVisible();
    // Each sample app prints its own name, so this is really that pod.
    await expect(viewer.locator('.row', { hasText: `host=${pod.name}` }).last()).toBeVisible();
    const newest = () => viewer.locator('.row').last().innerText();
    const before = await newest();
    await expect.poll(newest).not.toBe(before);
  }
});

test('merges the logs of several pods, or shows them side by side', async ({ page }) => {
  await page.goto('/logs?ns=payments');
  await page.getByRole('button', { name: 'Open all api pods' }).click();
  const viewer = page.locator('ps-log-viewer');
  for (const pod of pods('payments', 'api')) {
    const id = pod.name.split('-').at(-1)!;
    const row = viewer.locator('.row', { hasText: `host=${pod.name}` }).last();
    await expect(row.locator('.source')).toHaveText(id);
  }
  const times = await viewer.locator('.row .time').evaluateAll((list) => list.map((e) => (e as HTMLElement).title));
  // Compared to the millisecond, because the text drops trailing zeros.
  const ms = times.slice(0, 20).map((time) => Date.parse(time));
  expect(ms).toEqual(ms.toSorted((a, b) => a - b));
  await page.getByRole('button', { name: 'Side by side' }).click();
  await expect(viewer).toHaveCount(2);
  await expect.poll(openLogStreams, { timeout: 20_000 }).toBe(2);
});

test('ends the Kubernetes stream when the tab closes', async ({ page }) => {
  await expect.poll(openLogStreams, { timeout: 20_000 }).toBe(0);
  const [pod] = pods('payments', 'api');
  await page.goto(`/logs?ns=payments&log=${pod!.name}/api`);
  await expect(page.locator('ps-log-viewer .row').first()).toBeVisible();
  await expect.poll(openLogStreams, { timeout: 20_000 }).toBe(1);
  await page.close();
  await expect.poll(openLogStreams, { timeout: 20_000 }).toBe(0);
});
