import getGitHubCallbackRedirect from './getGitHubCallbackRedirect';

it.each([
  { state: 'signin-refresh:team:app' },
  { error: 'invalid-state', provider_state: 'install-github-app:team:app' },
])('returns to deployment settings for %o', (query) => {
  expect(getGitHubCallbackRedirect(query)).toBe(
    '/orgs/team/projects/app/deployments/settings?github-modal',
  );
});

it.each([
  { state: 'unrelated' },
  { error: 'unverified-user', state: 'signin-refresh:team:app' },
  { error: 'invalid-state', provider_state: 'unrelated' },
])('leaves other callbacks to authentication for %o', (query) => {
  expect(getGitHubCallbackRedirect(query)).toBeUndefined();
});
