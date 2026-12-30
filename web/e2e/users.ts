import { expect, type Page } from '@playwright/test';

export type User = 'adam' | 'olivia' | 'alice' | 'bob';

/** Signs in through the real login page of Dex. */
export async function signIn(page: Page, user: User, path = '/logs'): Promise<void> {
  await page.goto(path);
  await page.getByRole('link', { name: 'Sign in' }).click();
  await page.getByRole('textbox', { name: 'email address' }).fill(`${user}@example.com`);
  await page.getByRole('textbox', { name: 'Password' }).fill('podstory-local');
  await page.getByRole('button', { name: 'Login' }).click();
  await page.getByTitle(`${user}@example.com`).waitFor({ timeout: 15_000 });
}

/** Gives access through the API, as the person who is signed in on the page. */
export async function giveAccess(
  page: Page,
  to: User,
  namespace: string,
  role: 'viewer' | 'owner',
  seconds?: number,
): Promise<void> {
  const origin = new URL(page.url()).origin;
  const me = (await (await page.request.get(`${origin}/api/me`)).json()) as { csrfToken: string };
  const answer = await page.request.post(`${origin}/api/grants`, {
    headers: { 'X-CSRF-Token': me.csrfToken },
    data: {
      email: `${to}@example.com`,
      namespace,
      role,
      expiresAt: seconds ? new Date(Date.now() + seconds * 1000).toISOString() : null,
    },
  });
  expect(answer.status(), await answer.text()).toBe(201);
}
