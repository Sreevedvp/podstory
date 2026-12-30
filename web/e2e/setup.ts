import { test as setup } from '@playwright/test';
import { giveAccess, signIn, type User } from './users';

// A fresh database knows nobody. People exist once they have signed in, and the
// admin then gives alice access the way it is meant to happen.
setup('people and access', async ({ browser }) => {
  for (const user of ['olivia', 'alice', 'bob', 'adam'] satisfies User[]) {
    const context = await browser.newContext();
    const page = await context.newPage();
    await signIn(page, user);
    if (user === 'adam') {
      await giveAccess(page, 'olivia', 'payments', 'owner');
      await giveAccess(page, 'alice', 'payments', 'viewer', 4 * 3600);
      await giveAccess(page, 'alice', 'incidents', 'viewer', 2 * 3600);
      await giveAccess(page, 'bob', 'orders', 'viewer', 24 * 3600);
    }
    await context.close();
  }
});
