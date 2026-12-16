import { zodResolver } from '@hookform/resolvers/zod';
import bcrypt from 'bcryptjs';
import { useEffect, useState } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import { z } from 'zod';
import { useDialog } from '@/components/common/DialogProvider';
import { Form } from '@/components/form/Form';
import { FormInput } from '@/components/form/FormInput';
import { FormTextarea } from '@/components/form/FormTextarea';
import { CopyToClipboardButton } from '@/components/presentational/CopyToClipboardButton';
import { Button } from '@/components/ui/v3/button';
import {
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
} from '@/components/ui/v3/input-group';
import { Label } from '@/components/ui/v3/label';
import { Separator } from '@/components/ui/v3/separator';
import { useRemoteApplicationGQLClient } from '@/features/orgs/hooks/useRemoteApplicationGQLClient';
import ScopePicker from '@/features/orgs/projects/authentication/oauth2/ScopePicker';
import { generateClientSecret } from '@/features/orgs/projects/authentication/oauth2/utils';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import {
  GetOAuth2ClientsDocument,
  useInsertOAuth2ClientMutation,
} from '@/generated/graphql';
import type { DialogFormProps } from '@/types/common';
import { copy } from '@/utils/copy';

export interface CreateOAuth2ClientFormProps extends DialogFormProps {
  onCancel?: VoidFunction;
  onSubmit?: () => Promise<unknown>;
}

const DEFAULT_SCOPES = new Set(['openid', 'profile', 'email']);

const validationSchema = z.object({
  description: z.string(),
  redirectUris: z.string(),
});

type CreateOAuth2ClientFormValues = z.infer<typeof validationSchema>;

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function CreateOAuth2ClientForm({
  onSubmit,
  onCancel,
  location,
}: CreateOAuth2ClientFormProps) {
  const { onDirtyStateChange, closeDrawer } = useDialog();
  const remoteProjectGQLClient = useRemoteApplicationGQLClient();
  const [pendingSecret, setPendingSecret] = useState<string | null>(
    generateClientSecret,
  );
  const [selectedScopes, setSelectedScopes] =
    useState<Set<string>>(DEFAULT_SCOPES);

  const [insertOAuth2Client] = useInsertOAuth2ClientMutation({
    client: remoteProjectGQLClient,
    refetchQueries: [{ query: GetOAuth2ClientsDocument }],
  });

  const form = useForm<CreateOAuth2ClientFormValues>({
    defaultValues: {
      description: '',
      redirectUris: '',
    },
    reValidateMode: 'onSubmit',
    resolver: zodResolver(validationSchema),
  });

  const {
    formState: { isSubmitting, dirtyFields },
  } = form;

  const isDirty = Object.keys(dirtyFields).length > 0;

  useEffect(() => {
    onDirtyStateChange(isDirty, location);
  }, [isDirty, location, onDirtyStateChange]);

  function handleGenerateSecret() {
    const secret = generateClientSecret();
    setPendingSecret(secret);
    copy(secret, 'Client secret');
  }

  function handleRemoveSecret() {
    setPendingSecret(null);
  }

  async function handleCreate(values: CreateOAuth2ClientFormValues) {
    const redirectUris = values.redirectUris
      ? values.redirectUris
          .split('\n')
          .map((uri) => uri.trim())
          .filter(Boolean)
      : [];

    const scopes = Array.from(selectedScopes);

    let clientSecretHash: string | undefined;
    if (pendingSecret) {
      const salt = bcrypt.genSaltSync(10);
      clientSecretHash = bcrypt.hashSync(pendingSecret, salt);
    }

    await executeWithProjectToast(
      async () => {
        await insertOAuth2Client({
          variables: {
            object: {
              clientSecretHash,
              redirectUris,
              scopes,
              metadata: {
                description: values.description,
              },
            },
          },
        });

        await onSubmit?.();
        closeDrawer();
      },
      {
        loadingMessage: 'Creating OAuth2 client...',
        successMessage: 'OAuth2 client has been created successfully.',
        errorMessage: 'An error occurred while creating the OAuth2 client.',
      },
    );
  }

  return (
    <FormProvider {...form}>
      <Form
        onSubmit={handleCreate}
        className="grid grid-flow-row gap-6 px-6 pb-6"
      >
        <FormInput
          control={form.control}
          name="description"
          label="Description"
          placeholder="Describe this OAuth2 client"
          autoComplete="off"
          autoFocus
        />

        <FormTextarea
          control={form.control}
          name="redirectUris"
          label="Redirect URIs (one per line)"
          placeholder="https://example.com/callback"
          className="min-h-[80px]"
        />

        <div>
          <Label className="mb-2 block">Scopes</Label>
          <ScopePicker selected={selectedScopes} onChange={setSelectedScopes} />
        </div>

        <Separator />

        <div className="grid gap-2">
          <p className="font-medium text-foreground">Client Secret</p>
          <p className="text-muted-foreground text-sm">
            {pendingSecret
              ? 'A secret has been generated. The client will be created as confidential.'
              : 'No secret configured. The client will be created as public.'}
          </p>

          <InputGroup className="lg:w-1/2">
            <InputGroupInput
              readOnly
              value={pendingSecret ?? ''}
              placeholder="<no secret configured>"
              className="font-mono text-sm"
            />
            {pendingSecret && (
              <InputGroupAddon align="inline-end">
                <CopyToClipboardButton
                  textToCopy={pendingSecret}
                  title="Client secret"
                />
              </InputGroupAddon>
            )}
          </InputGroup>

          <div className="grid grid-flow-row items-center justify-start gap-1 pt-1">
            {pendingSecret && (
              <p className="text-muted-foreground text-xs">
                Copy this secret now. You will not be able to see it again after
                creating the client.
              </p>
            )}
            <div className="grid grid-flow-col items-center justify-start gap-1">
              <Button
                onClick={handleGenerateSecret}
                className="px-1 py-0.5 text-xs"
                variant="link"
                size="inline"
                type="button"
              >
                Generate a secret
              </Button>
            </div>
            {pendingSecret && (
              <div className="grid grid-flow-col items-center justify-start gap-1">
                <Button
                  variant="link"
                  size="inline"
                  onClick={handleRemoveSecret}
                  type="button"
                  className="px-1 py-0.5 text-destructive text-xs"
                >
                  Remove secret (make public)
                </Button>
              </div>
            )}
          </div>
        </div>

        <Separator />

        <div className="grid grid-flow-row gap-2">
          <Button type="submit" disabled={isSubmitting}>
            Create Client
          </Button>
          <Button variant="outline" onClick={onCancel}>
            Cancel
          </Button>
        </div>
      </Form>
    </FormProvider>
  );
}
