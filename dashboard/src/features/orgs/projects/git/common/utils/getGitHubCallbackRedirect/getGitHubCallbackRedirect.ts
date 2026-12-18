import type { NextRouter } from 'next/router';

// The GitHub App installation callback returns its state as provider_state
// alongside an invalid-state error. Reconnecting an account uses state instead.
export default function getGitHubCallbackRedirect({
  error,
  state,
  provider_state: providerState,
}: NextRouter['query']): string | undefined {
  const installing = error === 'invalid-state';
  if (error && !installing) {
    return undefined;
  }

  const value = installing ? providerState : state;
  const prefix = installing ? 'install-github-app:' : 'signin-refresh:';
  if (typeof value !== 'string' || !value.startsWith(prefix)) {
    return undefined;
  }

  const [, organizationSlug, projectSubdomain] = value.split(':');
  return `/orgs/${organizationSlug}/projects/${projectSubdomain}/deployments/settings?github-modal`;
}
