import type { ErrorResponse } from '@nhost/nhost-js/auth';
import type { FetchError } from '@nhost/nhost-js/fetch';
import { useState } from 'react';
import { Badge } from '@/components/ui/v3/badge';
import { Button } from '@/components/ui/v3/button';
import type { AuthorizationRequest } from '@/features/auth/OAuth2Consent/types/authorizationRequest';
import { useAuth } from '@/providers/Auth';
import { useNhostClient } from '@/providers/nhost';

function clientDisplayName(info: AuthorizationRequest): string {
  try {
    return new URL(info.redirectUri).hostname;
  } catch {
    return info.clientId;
  }
}

interface ConsentFormProps {
  authRequest: AuthorizationRequest;
}

export default function ConsentForm({ authRequest }: ConsentFormProps) {
  const nhost = useNhostClient();
  const { user } = useAuth();
  const [isAuthorizing, setIsAuthorizing] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function handleAuthorize() {
    setIsAuthorizing(true);
    setError(null);

    try {
      const consentResponse = await nhost.auth.oauth2LoginPost({
        requestId: authRequest.requestId,
      });
      window.location.href = consentResponse.body.redirectUri;
    } catch (err) {
      const fetchErr = err as FetchError<ErrorResponse>;
      setError(fetchErr.message || 'Authorization failed.');
      setIsAuthorizing(false);
    }
  }

  function handleCancel() {
    const url = new URL(authRequest.redirectUri);
    url.searchParams.set('error', 'access_denied');
    url.searchParams.set(
      'error_description',
      'The user denied the authorization request.',
    );
    if (authRequest.state) {
      url.searchParams.set('state', authRequest.state);
    }
    if (authRequest.issuer) {
      url.searchParams.set('iss', authRequest.issuer);
    }
    window.location.href = url.toString();
  }

  return (
    <div className="grid gap-6">
      <div className="grid gap-2 text-center">
        <h3 className="font-semibold text-xl">Authorize Application</h3>
        <p className="text-muted-foreground">
          The application with client ID <strong>{authRequest.clientId}</strong>{' '}
          running on <strong>{clientDisplayName(authRequest)}</strong> is
          requesting access to your account.
        </p>
      </div>

      <div className="grid gap-3">
        <div>
          <p className="font-medium text-muted-foreground text-sm">Client ID</p>
          <p className="break-all text-sm">{authRequest.clientId}</p>
        </div>
        <div>
          <p className="font-medium text-muted-foreground text-sm">
            Redirect URI
          </p>
          <p className="break-all text-sm">{authRequest.redirectUri}</p>
        </div>
        <div>
          <p className="font-medium text-muted-foreground text-sm">Scopes</p>
          <div className="flex flex-wrap gap-2 pt-1">
            {authRequest.scopes.map((scope) => (
              <Badge key={scope} variant="secondary">
                {scope}
              </Badge>
            ))}
          </div>
        </div>
      </div>

      <p className="text-center text-amber-500 text-xs">
        If you didn&apos;t initiate this flow or don&apos;t recognize the client
        ID or the redirect URI, we recommend you click on Cancel.
      </p>

      {error && <p className="text-center text-red-500">{error}</p>}

      {user && (
        <p className="text-center text-muted-foreground text-sm">
          Signed in as <strong>{user.email}</strong>
        </p>
      )}

      <div className="grid gap-2">
        <Button
          disabled={isAuthorizing}
          onClick={handleAuthorize}
          className="w-full"
        >
          {isAuthorizing ? 'Authorizing...' : 'Authorize'}
        </Button>
        <Button
          variant="outline"
          disabled={isAuthorizing}
          onClick={handleCancel}
          className="w-full"
        >
          Cancel
        </Button>
      </div>
    </div>
  );
}
