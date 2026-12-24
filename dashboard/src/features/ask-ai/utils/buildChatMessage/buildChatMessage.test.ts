import {
  buildChatMessage,
  readChatMessage,
  sameScope,
} from './buildChatMessage';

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
  expect(readChatMessage(message)).toEqual({
    context: page,
    content: question,
  });
  expect(sameScope(page, {})).toBe(false);
  expect(sameScope(page, { ...page, projectId: 'another' })).toBe(false);
  expect(sameScope(page, { ...page, organizationSlug: 'renamed' })).toBe(true);
  const project = { ...page, projectId: 'project' };
  expect(sameScope(project, { ...project, organizationId: 'new' })).toBe(true);
  expect(sameScope(page, { ...page, organizationId: 'new' })).toBe(false);
  expect(sameScope({}, {})).toBe(true);
  expect(sameScope(readChatMessage('Old question').context, {})).toBe(false);
  expect(readChatMessage(message.replace('{', '!'))).toEqual({
    content: question,
    context: undefined,
  });
});

it('excludes credentials, callback parameters, editor contents and token fragments', () => {
  const message = buildChatMessage('Help', {
    ...context,
    url: 'https://hidden:hidden@app.nhost.io/account?code=hidden&tab=security&ticket=hidden&query=hidden#access_token=hidden',
  });

  expect(message).toContain('https://app.nhost.io/account?tab=security');
  expect(message).not.toMatch(/hidden|organizationId|projectId/);
});
