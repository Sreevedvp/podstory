import type { Page } from '@playwright/test';

export type User = 'adam' | 'olivia' | 'alice' | 'bob';

/** Signs in through the real login page of Keycloak. */
export async function signIn(page: Page, user: User, path = '/logs'): Promise<void> {
  await page.goto(path);
  await page.getByRole('link', { name: 'Sign in' }).click();
  await page.getByLabel('Username or email').fill(user);
  await page.getByRole('textbox', { name: 'Password' }).fill('podstory-local');
  await page.getByRole('button', { name: 'Sign In' }).click();
  await page.getByText(`${user}@example.com`).waitFor({ timeout: 15_000 });
}
