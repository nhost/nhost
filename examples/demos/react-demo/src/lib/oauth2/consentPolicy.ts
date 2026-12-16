// Decides which scopes the consent page can grant to each client.
//
// With client ID metadata documents (CIMD) enabled, any app can use an HTTPS URL
// as its client ID, and Auth gives it the scopes in its metadata document,
// including `graphql` by default. So the consent page limits what third-party
// clients can get, and always approves with an explicit list of scopes.
// See https://docs.nhost.io/products/auth/oauth2-provider/cimd-clients#limiting-what-cimd-clients-can-access

const DEFAULT_THIRD_PARTY_SCOPES = [
  'openid',
  'profile',
  'email',
  'offline_access',
];

// Reads a space-separated list from an environment variable.
function readList(value: string | undefined): string[] {
  return value?.split(/\s+/).filter((item) => item !== '') ?? [];
}

// Clients trusted with every scope they request, usually this project's own
// apps. Every other client ID is a third party, even if it's registered.
const trustedClientIds = new Set(
  readList(import.meta.env.VITE_OAUTH2_TRUSTED_CLIENT_IDS),
);

// Third-party clients to accept, by exact client ID. Empty accepts any.
const allowedThirdPartyClientIds = new Set(
  readList(import.meta.env.VITE_OAUTH2_ALLOWED_THIRD_PARTY_CLIENT_IDS),
);

// The only scopes a third-party client can get.
const configuredThirdPartyScopes = readList(
  import.meta.env.VITE_OAUTH2_THIRD_PARTY_SCOPES,
);
const thirdPartyScopes = new Set(
  configuredThirdPartyScopes.length > 0
    ? configuredThirdPartyScopes
    : DEFAULT_THIRD_PARTY_SCOPES,
);

/**
 * Returns the requested scopes the consent page can grant, in request order and
 * without duplicates. An empty list means the request must be denied.
 */
export function grantableScopes(
  clientId: string,
  requestedScopes: string[],
): string[] {
  const requested = [...new Set(requestedScopes)];
  if (trustedClientIds.has(clientId)) {
    return requested;
  }
  if (
    allowedThirdPartyClientIds.size > 0 &&
    !allowedThirdPartyClientIds.has(clientId)
  ) {
    return [];
  }
  return requested.filter((scope) => thirdPartyScopes.has(scope));
}
