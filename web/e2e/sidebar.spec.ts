import { expect, test } from '@playwright/test';
import { signIn } from './users';

test('the sidebar can be resized and hidden, and remembers it', async ({ page }) => {
  await signIn(page, 'alice', '/logs?ns=payments');
  const sidebar = page.getByRole('complementary');
  const width = async () => Math.round((await sidebar.boundingBox())!.width);
  const handle = page.getByRole('separator', { name: 'Width of the sidebar' });
  await expect.poll(width).toBe(280);

  await handle.hover();
  await page.mouse.down();
  await page.mouse.move(420, 300, { steps: 5 });
  await page.mouse.up();
  await expect.poll(width).toBe(420);
  // It neither disappears nor takes over the page.
  await handle.hover();
  await page.mouse.down();
  await page.mouse.move(20, 300, { steps: 5 });
  await page.mouse.up();
  await expect.poll(width).toBe(220);
  await handle.focus();
  await page.keyboard.press('ArrowRight');
  await expect.poll(width).toBe(236);

  await page.reload();
  await expect(page.locator('.pod').first()).toBeVisible();
  await expect.poll(width).toBe(236);
  await page.getByRole('button', { name: 'Hide sidebar' }).click();
  await expect.poll(width).toBe(48);
  await page.getByRole('link', { name: 'Access' }).click();
  await expect(page.getByRole('heading', { name: 'Access', level: 1 })).toBeVisible();
  await expect.poll(width).toBe(48);
  await page.getByRole('button', { name: 'Show sidebar' }).click();
  await expect.poll(width).toBe(236);
});
