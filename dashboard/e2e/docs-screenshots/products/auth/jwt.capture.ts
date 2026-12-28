import { expect, test } from '@playwright/test';
import {
  captureScreen,
  openDashboard,
} from '@/e2e/docs-screenshots/dashboard-capture';

test('capture the three JWT configuration modes without exposing key material', async ({
  page,
}) => {
  await openDashboard(page);
  await page.getByRole('link', { name: 'Auth', exact: true }).click();
  await page
    .getByRole('navigation', { name: 'Auth section navigation' })
    .getByRole('link', { name: 'Settings', exact: true })
    .click();
  await page.getByRole('link', { name: 'JWT', exact: true }).click();
  await expect(
    page.getByText('JSON Web Token Settings', { exact: true }),
  ).toBeVisible();

  await page.getByRole('radio', { name: /^Symmetric key/ }).check();
  const symmetricKey = page.getByPlaceholder('Enter symmetric key');
  await symmetricKey.fill('{{ secrets.JWT_SIGNING_KEY }}');
  await captureScreen(page, 'auth/jwt/symmetric.png');

  await page.getByRole('radio', { name: /^Asymmetric key/ }).check();
  await page.getByLabel('Key ID', { exact: true }).fill('example-key');
  const publicKey = page.getByLabel('Public Key', { exact: true });
  const signingKey = page.getByLabel('Signing key', { exact: true });
  // Chromium can asynchronously underline secret references as misspellings.
  for (const field of [publicKey, signingKey]) {
    await field.evaluate((element) => {
      element.setAttribute('spellcheck', 'false');
    });
  }
  await publicKey.fill('{{ secrets.JWT_PUBLIC_KEY }}');
  await signingKey.fill('{{ secrets.JWT_PRIVATE_KEY }}');
  await captureScreen(page, 'auth/jwt/asymmetric.png');

  await page.getByRole('radio', { name: /^External signing/ }).check();
  await page.getByRole('radio', { name: 'JWK Endpoint', exact: true }).check();
  await page
    .getByLabel('JWK URL', { exact: true })
    .fill('https://auth.example.com/.well-known/jwks.json');
  await captureScreen(page, 'auth/jwt/external.png');
});
