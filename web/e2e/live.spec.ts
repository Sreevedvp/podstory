import { expect, test } from '@playwright/test';
import { openLogStreams, pods } from './cluster';

test('shows live logs from every node', async ({ page }) => {
  const api = pods('payments', 'api');
  expect(new Set(api.map((pod) => pod.node)).size).toBeGreaterThanOrEqual(2);
  await page.goto('/logs?ns=payments');
  for (const pod of api) {
    await page.locator('li', { hasText: pod.name }).getByRole('link', { name: 'api', exact: true }).click();
    const viewer = page.locator('ps-log-viewer');
    await expect(viewer.getByText('Live', { exact: true })).toBeVisible();
    // Each sample app prints its own name, so this is really that pod.
    await expect(viewer.locator('.row', { hasText: `host=${pod.name}` }).last()).toBeVisible();
    const newest = () => viewer.locator('.row').last().innerText();
    const before = await newest();
    await expect.poll(newest).not.toBe(before);
  }
});

test('ends the Kubernetes stream when the tab closes', async ({ page }) => {
  await expect.poll(openLogStreams, { timeout: 20_000 }).toBe(0);
  const [pod] = pods('payments', 'api');
  await page.goto(`/logs?ns=payments&pod=${pod!.name}&container=api`);
  await expect(page.locator('ps-log-viewer .row').first()).toBeVisible();
  await expect.poll(openLogStreams, { timeout: 20_000 }).toBe(1);
  await page.close();
  await expect.poll(openLogStreams, { timeout: 20_000 }).toBe(0);
});
