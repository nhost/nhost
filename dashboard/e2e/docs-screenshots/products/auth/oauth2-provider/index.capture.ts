import { expect, test } from '@playwright/test';
import {
  captureScreen,
  openDashboard,
} from '@/e2e/docs-screenshots/dashboard-capture';

const MCP_IMAGES = 'products/ai/mcp/authentication';

test('capture the local OAuth2 provider and MCP client discovery settings', async ({
  page,
}) => {
  await openDashboard(page);
  await page.getByRole('link', { name: 'Auth', exact: true }).click();
  await page
    .getByRole('navigation', { name: 'Auth section navigation' })
    .getByRole('link', { name: 'Settings', exact: true })
    .click();
  await page
    .getByRole('link', { name: 'OAuth2 Provider', exact: true })
    .click();
  const provider = page.getByRole('switch', { name: 'Toggle OAuth2 Provider' });
  await expect(provider).toBeChecked();
  const login = page.getByRole('textbox', { name: 'Login URL', exact: true });
  await expect(login).toHaveValue('http://localhost:3000/oauth2/login');
  await captureScreen(page, 'products/auth/oauth2/settings.png');
  await captureScreen(page, `${MCP_IMAGES}/oauth2-provider.png`);
  await login.fill('https://app.example.com/oauth2/login');
  await captureScreen(page, `${MCP_IMAGES}/oauth2-provider-configs.png`);
  const cimd = page.getByRole('switch', {
    name: 'Toggle Client ID Metadata Document',
  });
  await cimd.check();
  await expect(cimd).toBeChecked();
  await captureScreen(page, `${MCP_IMAGES}/cimd.png`);
});
