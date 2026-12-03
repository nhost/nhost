import { expect, test } from '@playwright/test';
import {
  captureScreen,
  openDashboard,
} from '@/e2e/docs-screenshots/dashboard-capture';

test('capture the email and SMS sign-in settings', async ({ page }) => {
  await openDashboard(page);
  await page.getByRole('link', { name: 'Auth', exact: true }).click();
  await page
    .getByRole('navigation', { name: 'Auth section navigation' })
    .getByRole('link', { name: 'Settings', exact: true })
    .click();
  await page
    .getByRole('link', { name: 'Sign-In Methods', exact: true })
    .click();
  const email = page.getByRole('switch', {
    name: 'Toggle One-Time Passwords over email',
  });
  await email.check();
  await email.evaluate((control) =>
    control.scrollIntoView({ block: 'center' }),
  );
  await captureScreen(page, 'auth/sign-in-otp.png');

  const sms = page.getByRole('switch', { name: 'Toggle Phone Number (SMS)' });
  await sms.check();
  const sid = page.getByLabel('Account SID', { exact: true });
  await expect(sid).toBeVisible();
  await sid.evaluate((control) => control.scrollIntoView({ block: 'center' }));
  await captureScreen(page, 'products/auth/otp/sms/phone-number.png');
});
