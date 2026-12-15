import type { ErrorResponse, OAuth2LoginResponse } from '@nhost/nhost-js/auth';
import type { FetchError } from '@nhost/nhost-js/fetch';
import { type JSX, useEffect, useState } from 'react';
import { Link, useLocation } from 'react-router';
import { useAuth } from '../lib/nhost/AuthProvider';
import { grantableScopes } from '../lib/oauth2/consentPolicy';

const SCOPE_DESCRIPTIONS: Record<string, string> = {
  openid: 'Confirm who you are',
  profile: 'See your name, picture and locale',
  email: 'See your email address',
  phone: 'See your phone number',
  offline_access: 'Keep access after you leave the app',
  graphql:
    'Read and change your data through the GraphQL API, with all your roles',
};

const GRAPHQL_ROLE_PREFIX = 'graphql:role:';

function describeScope(scope: string): string | undefined {
  if (scope.startsWith(GRAPHQL_ROLE_PREFIX)) {
    const role = scope.slice(GRAPHQL_ROLE_PREFIX.length);
    return `Read and change your data through the GraphQL API as ${role}`;
  }
  return SCOPE_DESCRIPTIONS[scope];
}

// A URL client ID (CIMD) is shown by its host, which published the metadata
// document. Other client IDs are shown as they are.
function clientDisplayName(clientId: string): string {
  return URL.canParse(clientId) ? new URL(clientId).hostname : clientId;
}

// Auth has no deny endpoint: the consent page sends the error response to the
// client's callback itself, with the issuer and the client's original state.
function denialRedirectUrl(request: OAuth2LoginResponse): string {
  const callback = new URL(request.redirectUri);
  callback.searchParams.set('error', 'access_denied');
  callback.searchParams.set(
    'error_description',
    'The user denied the authorization request.',
  );
  callback.searchParams.set('iss', request.issuer);
  if (request.state !== undefined) {
    callback.searchParams.set('state', request.state);
  }
  return callback.toString();
}

export default function Consent(): JSX.Element {
  const { nhost, isAuthenticated, user } = useAuth();
  const location = useLocation();
  const params = new URLSearchParams(location.search);
  const requestId = params.get('request_id');

  const [authRequest, setAuthRequest] = useState<OAuth2LoginResponse | null>(
    null,
  );
  const [selectedScopes, setSelectedScopes] = useState<string[]>([]);
  const [isLoading, setIsLoading] = useState(false);
  const [isFetching, setIsFetching] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!requestId) {
      setError(
        'Missing request_id parameter. This page should be accessed via an OAuth2 authorization flow.',
      );
      setIsFetching(false);
      return;
    }

    const fetchAuthRequest = async () => {
      try {
        const response = await nhost.auth.oauth2LoginGet({
          request_id: requestId,
        });
        setAuthRequest(response.body);
        setSelectedScopes(
          grantableScopes(response.body.clientId, response.body.scopes),
        );
      } catch (err) {
        const fetchErr = err as FetchError<ErrorResponse>;
        setError(fetchErr.message || 'Failed to load authorization request.');
      } finally {
        setIsFetching(false);
      }
    };

    fetchAuthRequest();
  }, [nhost, requestId]);

  const signInUrl = `/signin?redirect=${encodeURIComponent(`/oauth2/consent?request_id=${requestId}`)}`;
  const grantable = authRequest
    ? grantableScopes(authRequest.clientId, authRequest.scopes)
    : [];

  const toggleScope = (scope: string) => {
    setSelectedScopes((current) =>
      current.includes(scope)
        ? current.filter((selected) => selected !== scope)
        : [...current, scope],
    );
  };

  const handleAuthorize = async () => {
    if (!authRequest) return;
    // Send only scopes the policy allows, whatever the checkboxes hold.
    const scopes = grantable.filter((scope) => selectedScopes.includes(scope));

    setIsLoading(true);
    setError(null);

    try {
      // Always send `scopes`: leaving it out grants every requested scope.
      const consentResponse = await nhost.auth.oauth2LoginPost({
        requestId: authRequest.requestId,
        scopes,
      });

      window.location.href = consentResponse.body.redirectUri;
    } catch (err) {
      const fetchErr = err as FetchError<ErrorResponse>;
      setError(fetchErr.message || 'Authorization failed.');
      setIsLoading(false);
    }
  };

  const handleDeny = () => {
    if (!authRequest) return;
    window.location.href = denialRedirectUrl(authRequest);
  };

  if (isFetching) {
    return (
      <div className="flex flex-col items-center justify-center">
        <div className="glass-card w-full p-8">
          <p className="text-center text-muted">
            Loading authorization request...
          </p>
        </div>
      </div>
    );
  }

  if (!authRequest) {
    return (
      <div className="flex flex-col items-center justify-center">
        <div className="glass-card w-full p-8">
          <h2 className="text-2xl mb-6">Error</h2>
          {error && <div className="alert alert-error">{error}</div>}
        </div>
      </div>
    );
  }

  const requestedScopes = [...new Set(authRequest.scopes)];
  const blockedScopes = requestedScopes.filter(
    (scope) => !grantable.includes(scope),
  );
  const appName = clientDisplayName(authRequest.clientId);

  return (
    <div className="flex flex-col items-center justify-center">
      <h1 className="text-3xl mb-6 gradient-text">Authorize Application</h1>

      <div className="glass-card w-full p-8 mb-6">
        <h2 className="text-2xl mb-2" style={{ wordBreak: 'break-all' }}>
          {appName} wants to access your account
        </h2>
        <p className="text-sm text-muted mb-6">
          {isAuthenticated && user ? (
            <>
              Signed in as <strong>{user.email}</strong>
            </>
          ) : (
            'Sign in to choose what to share.'
          )}
        </p>

        <dl className="client-details mb-6">
          <dt>Client ID</dt>
          <dd>{authRequest.clientId}</dd>
          <dt>Redirects to</dt>
          <dd>{authRequest.redirectUri}</dd>
        </dl>

        {grantable.length > 0 && (
          <>
            <p className="scope-section-label">
              Choose what {appName} can access
            </p>
            <ul className="scope-list">
              {grantable.map((scope) => (
                <li key={scope}>
                  <label className="scope-row">
                    <input
                      type="checkbox"
                      checked={selectedScopes.includes(scope)}
                      disabled={isLoading}
                      onChange={() => toggleScope(scope)}
                    />
                    <span className="scope-row-text">
                      {describeScope(scope) ?? scope}
                    </span>
                    <code className="scope-row-name">{scope}</code>
                  </label>
                </li>
              ))}
            </ul>
          </>
        )}

        {blockedScopes.length > 0 && (
          <>
            <p className="scope-section-label">Not available to this app</p>
            <ul className="scope-list scope-list-blocked">
              {blockedScopes.map((scope) => (
                <li key={scope} className="scope-row">
                  <span className="scope-row-icon" aria-hidden="true">
                    ✕
                  </span>
                  <span className="scope-row-text">
                    {describeScope(scope) ?? scope}
                  </span>
                  <code className="scope-row-name">{scope}</code>
                </li>
              ))}
            </ul>
          </>
        )}

        {grantable.length === 0 && (
          <div className="alert alert-error">
            This app can't be given access to your account. Deny the request to
            return to the app.
          </div>
        )}

        {error && <div className="alert alert-error">{error}</div>}

        {isAuthenticated &&
          grantable.length > 0 &&
          selectedScopes.length === 0 && (
            <p className="text-sm text-muted mb-4">
              Select at least one permission, or deny the request.
            </p>
          )}

        <div className="flex space-x-2">
          <button
            type="button"
            className="btn btn-outline flex-1"
            disabled={isLoading}
            onClick={handleDeny}
          >
            Deny
          </button>
          {grantable.length > 0 &&
            (isAuthenticated ? (
              <button
                type="button"
                className="btn btn-primary flex-1"
                disabled={isLoading || selectedScopes.length === 0}
                onClick={handleAuthorize}
              >
                {isLoading ? 'Authorizing...' : 'Authorize'}
              </button>
            ) : (
              <Link
                to={signInUrl}
                className="btn btn-primary flex-1 text-center"
              >
                Sign in
              </Link>
            ))}
        </div>
      </div>
    </div>
  );
}
