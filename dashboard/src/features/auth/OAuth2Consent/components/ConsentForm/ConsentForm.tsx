import { zodResolver } from '@hookform/resolvers/zod';
import { useForm } from 'react-hook-form';
import { Badge } from '@/components/ui/v3/badge';
import { Button } from '@/components/ui/v3/button';
import { Form } from '@/components/ui/v3/form';
import { Spinner } from '@/components/ui/v3/spinner';
import { ProjectChoiceField } from '@/features/auth/OAuth2Consent/components/ProjectChoiceField';
import { useAuthorize } from '@/features/auth/OAuth2Consent/hooks/useAuthorize';
import type { AuthorizationRequest } from '@/features/auth/OAuth2Consent/types/authorizationRequest';
import {
  canChooseProjects,
  getProjectChoice,
  type ProjectChoice,
  projectChoiceSchema,
} from '@/features/auth/OAuth2Consent/utils/projectChoice';
import { useGetMcpAccessQuery } from '@/generated/graphql';
import { useAuth } from '@/providers/Auth';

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
  const { user } = useAuth();
  const { authorize, isAuthorizing, error } = useAuthorize(authRequest);
  const choosesProjects = canChooseProjects(authRequest.scopes);
  const options = useGetMcpAccessQuery({
    variables: { clientID: authRequest.clientId, userID: user?.id },
    skip: !choosesProjects || !user,
    notifyOnNetworkStatusChange: true,
  });
  const form = useForm<ProjectChoice>({
    defaultValues: { access: '', organizations: {} },
    values: options.data && getProjectChoice(options.data),
    resolver: zodResolver(projectChoiceSchema),
  });
  const handleAuthorize = choosesProjects
    ? form.handleSubmit(authorize)
    : () => authorize(null);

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

      {options.loading && <Spinner size="small">Loading projects...</Spinner>}

      {options.error && !options.loading && (
        <div className="flex items-center justify-between gap-3">
          <p role="alert" className="text-destructive text-sm">
            Your projects could not be loaded.
          </p>
          <Button variant="outline" size="sm" onClick={() => options.refetch()}>
            Try again
          </Button>
        </div>
      )}

      {options.data && (
        <Form {...form}>
          <fieldset disabled={isAuthorizing} className="min-w-0">
            <ProjectChoiceField control={form.control} options={options.data} />
          </fieldset>
        </Form>
      )}

      <p className="text-center text-amber-500 text-xs">
        If you didn&apos;t initiate this flow or don&apos;t recognize the client
        ID or the redirect URI, we recommend you click on Cancel.
      </p>

      {error && (
        <p role="alert" className="text-center text-red-500">
          {error}
        </p>
      )}

      {user && (
        <p className="text-center text-muted-foreground text-sm">
          Signed in as <strong>{user.email}</strong>
        </p>
      )}

      <div className="grid gap-2">
        <Button
          disabled={isAuthorizing || (choosesProjects && !options.data)}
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
