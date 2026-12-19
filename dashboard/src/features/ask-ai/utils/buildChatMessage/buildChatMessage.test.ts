import { buildChatMessage, readChatMessage } from './buildChatMessage';

const context = {
  title: 'Usage - Nhost',
  timeZone: 'Europe/Madrid',
  timestamp: '2026-01-15T12:00:00.000Z',
};

it('preserves the absolute navigation URL and delimits the user question', () => {
  const page = {
    ...context,
    organizationId: 'org-id',
    url: 'https://app.nhost.io/orgs/example/billing/usage?usageRange=30d&tab=projects#storage',
  };
  const question = 'What changed?\nShow me a breakdown.';
  const message = buildChatMessage(question, page);

  expect(message).toContain(JSON.stringify(page));
  expect(message.endsWith(`\n\nUser message:\n${question}`)).toBe(true);
  expect(message).not.toContain('projectId');
  expect(readChatMessage(message, page)).toEqual({
    context: page,
    content: question,
  });
  expect(readChatMessage(message, {})).toBeNull();
  expect(
    readChatMessage(message, { ...page, projectId: 'another' }),
  ).toBeNull();
  expect(readChatMessage('Old question without a scope', page)).toBeNull();
  expect(readChatMessage(message.replace('{', '!'), page)).toBeNull();
});

it('excludes credentials, callback parameters, editor contents and token fragments', () => {
  const message = buildChatMessage('Help', {
    ...context,
    url: 'https://hidden:hidden@app.nhost.io/account?code=hidden&tab=security&ticket=hidden&query=hidden#access_token=hidden',
  });

  expect(message).toContain('https://app.nhost.io/account?tab=security');
  expect(message).not.toMatch(/hidden|organizationId|projectId/);
});
