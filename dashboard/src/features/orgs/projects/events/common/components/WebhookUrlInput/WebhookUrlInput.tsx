import { ChevronDown } from 'lucide-react';
import { useRouter } from 'next/router';
import type { ReactNode } from 'react';
import type { Control, FieldPath, FieldValues } from 'react-hook-form';
import {
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/v3/form';
import {
  type InputSuggestion,
  InputWithSuggestions,
} from '@/components/ui/v3/input-with-suggestions';
import { useGetNhostFunctions } from '@/features/orgs/projects/serverless-functions/hooks/useGetNhostFunctions';

const FUNCTIONS_URL_TEMPLATE = '{{NHOST_FUNCTIONS_URL}}';

interface WebhookUrlInputProps<TFieldValues extends FieldValues> {
  control: Control<TFieldValues>;
  name: FieldPath<TFieldValues>;
  label: ReactNode;
  placeholder?: string;
}

export default function WebhookUrlInput<TFieldValues extends FieldValues>({
  control,
  name,
  label,
  placeholder,
}: WebhookUrlInputProps<TFieldValues>) {
  // TEMP FAKE FUNCTIONS: preview only, remove before committing.
  const { data: realFunctions } = useGetNhostFunctions();
  const functions = realFunctions.length
    ? realFunctions
    : [
        'send-report',
        'cleanup-sessions',
        'notify-slack',
        'resize-image',
        'stripe-webhook',
        'sync-users',
        'daily-digest',
        'export-csv',
        'generate-invoice',
        'welcome-email',
        'password-reset',
        'audit-log',
        'refresh-cache',
        'billing/charge',
        'billing/refund',
        'billing/usage',
        'auth/verify',
        'auth/sso-callback',
        'ai/summarize',
        'ai/embed',
        'reports/weekly',
        'reports/monthly',
        'backup-db',
        'purge-files',
        'notify-discord',
        'notify-email',
        'notify-sms',
        'geo-lookup',
        'pdf-render',
        'thumbnail',
        'search-index',
        'translate',
        'webhook-relay',
        'health-check',
        'metrics-push',
        'archive-orders',
        'import-products',
        'calc-shipping',
        'tax-rates',
        'zapier-hook',
      ].map((fake) => ({ route: `/${fake}` }));
  const { query } = useRouter();
  const functionsHref = `/orgs/${query.orgSlug}/projects/${query.appSubdomain}/functions/browser`;

  // Note: functions are filled in as a template, not their full address, so
  // the job keeps working on every environment.
  const suggestions: InputSuggestion[] = [...functions]
    .sort((a, b) => a.route.localeCompare(b.route))
    .map(({ route }) => ({
      label: route,
      value: `${FUNCTIONS_URL_TEMPLATE}${route.startsWith('/') ? '' : '/'}${route}`,
    }));

  return (
    <FormField
      control={control}
      name={name}
      render={({ field, fieldState }) => (
        <FormItem>
          <FormLabel>{label}</FormLabel>
          <FormControl>
            <InputWithSuggestions
              ref={field.ref}
              name={field.name}
              value={typeof field.value === 'string' ? field.value : ''}
              onChange={field.onChange}
              onBlur={field.onBlur}
              suggestions={suggestions}
              placeholder={placeholder}
              aria-invalid={fieldState.invalid}
              className="!bg-transparent border-border aria-[invalid=true]:border-destructive"
              endAdornment={
                <ChevronDown
                  aria-hidden
                  className="size-4 text-muted-foreground"
                />
              }
              header={
                <div className="flex items-center justify-between text-xs">
                  <span className="font-medium text-foreground">
                    Your functions
                  </span>
                  <span className="text-muted-foreground">Type to filter</span>
                </div>
              }
              emptyContent={
                field.value ? undefined : (
                  <span className="text-muted-foreground">
                    No functions yet.{' '}
                    <a
                      href={functionsHref}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="text-primary hover:underline"
                    >
                      Go to Functions
                    </a>
                  </span>
                )
              }
            />
          </FormControl>
          <FormMessage />
        </FormItem>
      )}
    />
  );
}
