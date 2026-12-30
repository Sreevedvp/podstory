import { expect, test } from '@playwright/test';
import { signIn } from './users';

const crash = 'why-did-it-crash';
const start = 'why-wont-it-start';

// One deliberately broken pod for each rule, from deploy/local/samples.
const incidents = [
  { pod: 'out-of-memory', container: 'report', ask: crash, title: 'The container was killed for running out of memory', certainty: 'Confirmed by Kubernetes', evidence: 'OOMKilled', log: 'loading 48 million rows' },
  { pod: 'image-typo', container: 'web', ask: start, title: 'The image could not be pulled', certainty: 'Confirmed by Kubernetes', evidence: 'busybox:does-not-exist', log: 'never started' },
  { pod: 'missing-config', container: 'web', ask: start, title: 'Required configuration is missing or invalid', certainty: 'Confirmed by Kubernetes', evidence: 'web-settings', log: 'never started' },
  { pod: 'no-room', container: 'model', ask: start, title: 'No node could take this pod', certainty: 'Confirmed by Kubernetes', evidence: 'Insufficient memory', log: 'never started' },
  { pod: 'wrong-command', container: 'web', ask: start, title: 'The container could not be started', certainty: 'Confirmed by Kubernetes', evidence: '/app/serverr', log: '' },
  { pod: 'stuck-app', container: 'app', ask: crash, title: 'A failed health check probably caused the restart', certainty: 'Likely', evidence: 'no answer from :8080', log: 'waiting for a database lock' },
  { pod: 'bad-password', container: 'orders', ask: crash, title: 'The app exited with code 3', certainty: 'Exit confirmed, cause unknown', evidence: 'Exit code', log: 'password authentication failed' },
  { pod: 'force-stopped', container: 'worker', ask: crash, title: 'The process was force-stopped', certainty: 'Cause unknown', evidence: '137', log: 'processing batch 7' },
];

test('explains every broken pod', async ({ page }) => {
  await signIn(page, 'alice');
  for (const { pod, container, ask, title, certainty, evidence, log } of incidents) {
    await test.step(pod, async () => {
      const story = page.locator('ps-crash-story');
      // A fresh cluster needs a moment until each pod has failed.
      await expect(async () => {
        await page.goto(`/logs?ns=incidents&log=${pod}/${container}&ask=${ask}`);
        await expect(story.getByRole('heading', { level: 2 })).toHaveText(title, { timeout: 4_000 });
      }).toPass({ timeout: 60_000 });
      await expect(story.locator('.certainty')).toHaveText(certainty);
      await expect(story.locator('.verdict dl')).toContainText(evidence);
      await expect(story.locator('ps-log-lines')).toContainText(log);
      await expect(story.locator('.verdict')).not.toContainText('CrashLoopBackOff');
    });
  }
});

test('masks secrets in stories and live logs', async ({ page }) => {
  await signIn(page, 'alice', `/logs?ns=incidents&log=bad-password/orders&ask=${crash}`);
  const lines = page.locator('ps-log-lines');
  await expect(lines).toContainText('postgres://orders:[redacted]@db:5432/orders');
  await expect(lines).toContainText('db_password=[redacted]');
  await expect(page.locator('body')).not.toContainText('Winter-2026');

  await page.getByRole('tab', { name: 'Logs before the crash' }).click();
  await expect(lines).toContainText('using settings');
  await expect(page.locator('body')).not.toContainText('Winter-2026');

  await page.getByRole('tab', { name: 'Recent errors' }).click();
  await expect(lines).toContainText('could not start: no database');
  await expect(lines).not.toContainText('using settings');

  await page.getByRole('tab', { name: 'Live log' }).click();
  await expect(page.locator('ps-log-viewer .row', { hasText: 'using settings' }).first()).toContainText('[redacted]');
  await expect(page.locator('body')).not.toContainText('Winter-2026');
});

test('leads from a namespace to the reason', async ({ page }) => {
  await signIn(page, 'alice', '/logs?ns=incidents');
  await expect(page.locator('tbody tr', { hasText: 'image-typo' }).first()).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Namespace events' })).toBeVisible();
  await page.getByRole('button', { name: 'Explain out-of-memory' }).click();
  await expect(page.locator('ps-crash-story').getByRole('heading', { level: 2 })).toContainText('out of memory');
  await expect(page.getByRole('tab', { name: 'Why did it crash?' })).toHaveAttribute('aria-selected', 'true');
});

test('answers need access too', async ({ page }) => {
  await signIn(page, 'bob');
  for (const path of ['presets/unhealthy-pods', 'presets/why-did-it-crash?pod=out-of-memory', 'pods/out-of-memory/story']) {
    expect((await page.request.get(`/api/namespaces/incidents/${path}`)).status(), path).toBe(403);
  }
});
