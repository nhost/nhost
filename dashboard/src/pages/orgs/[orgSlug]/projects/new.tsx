import { Check } from 'lucide-react';
import { useRouter } from 'next/router';
import type { FormEvent, ReactElement } from 'react';
import { useState } from 'react';
import slugify from 'slugify';
import { AppLayout } from '@/components/layout/AppLayout';
import { Container } from '@/components/layout/Container';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/v3/alert';
import { Button, ButtonWithLoading } from '@/components/ui/v3/button';
import { Input } from '@/components/ui/v3/input';
import { Label } from '@/components/ui/v3/label';
import { Spinner } from '@/components/ui/v3/spinner';
import { OrganizationScope } from '@/features/orgs/guards/OrganizationScope';
import { useOrgs } from '@/features/orgs/projects/hooks/useOrgs';
import { execPromiseWithErrorToast } from '@/features/orgs/utils/execPromiseWithErrorToast';
import { getCreateProjectErrorMessage } from '@/features/orgs/utils/getCreateProjectErrorMessage';
import {
  type GetOrganizationsQuery,
  type PrefetchNewAppRegionsFragment,
  useInsertOrgApplicationMutation,
  usePrefetchNewAppQuery,
} from '@/generated/graphql';
import { useSubmitState } from '@/hooks/useSubmitState';
import { analytics } from '@/lib/segment';
import { cn } from '@/lib/utils';
import { getErrorMessage } from '@/utils/getErrorMessage';
import { getFlagEmoji } from '@/utils/getFlagEmoji';

interface NewAppPageProps {
  regions: PrefetchNewAppRegionsFragment[];
  org: GetOrganizationsQuery['organizations'][0];
  preSelectedRegion: PrefetchNewAppRegionsFragment;
}

// A playful greeting in the local language when a region is hovered or picked.
// Regions not listed get the generic one.
const REGION_GREETINGS: Record<string, string> = {
  frankfurt: "Hallo, wie geht's?",
  london: "Hello. How's it going?",
  mumbai: 'Namaste, kaise ho?',
  'n. virginia': "Hey, how's it going?",
  'north virginia': "Hey, how's it going?",
  oregon: 'Hey there!',
  'são paulo': 'Oi, tudo bem?',
  'sao paulo': 'Oi, tudo bem?',
  singapore: 'Hello, ready to build?',
  sydney: "G'day, how are ya?",
  stockholm: 'Hej, hur mår du?',
};

function getRegionGreeting(cityName: string) {
  return REGION_GREETINGS[cityName.toLowerCase()] ?? 'Hello! Ready to build?';
}

interface RegionOption {
  id: string;
  city: string;
  country: string;
  code: string;
  disabled: boolean;
}

function RegionCard({
  region,
  selected,
  onSelect,
  onHoverChange,
}: {
  region: RegionOption;
  selected: boolean;
  onSelect: () => void;
  onHoverChange: (hovered: boolean) => void;
}) {
  return (
    // biome-ignore lint/a11y/useSemanticElements: custom radio-group option, not a native form control
    <button
      type="button"
      role="radio"
      aria-checked={selected}
      disabled={region.disabled}
      onClick={onSelect}
      onMouseEnter={() => onHoverChange(true)}
      onMouseLeave={() => onHoverChange(false)}
      onFocus={() => onHoverChange(true)}
      onBlur={() => onHoverChange(false)}
      className={cn(
        'flex w-full items-center gap-3 rounded-md border px-3 py-2.5 text-left transition-colors',
        'focus:outline-none focus-visible:ring-2 focus-visible:ring-ring',
        'disabled:cursor-not-allowed disabled:opacity-50',
        selected
          ? 'border-primary bg-primary/[0.06]'
          : 'bg-background hover:border-primary/60',
      )}
    >
      <span aria-hidden="true" className="shrink-0 text-xl leading-none">
        {getFlagEmoji(region.code)}
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate font-medium text-sm">
          {region.city}
        </span>
        <span className="block truncate text-muted-foreground text-xs">
          {region.country}
        </span>
      </span>
      {region.disabled ? (
        <span className="shrink-0 text-muted-foreground text-xs">
          Unavailable
        </span>
      ) : (
        selected && <Check className="h-4 w-4 shrink-0 text-primary" />
      )}
    </button>
  );
}

/**
 * New project in the current organization: a name and a region. There's no
 * organization picker, a project is always created where the user is.
 */
export function NewProjectPageContent({
  regions,
  org,
  preSelectedRegion,
}: NewAppPageProps) {
  const router = useRouter();
  const [name, setName] = useState('');
  const [selectedRegionId, setSelectedRegionId] = useState(
    preSelectedRegion.id,
  );
  const [hoveredRegionId, setHoveredRegionId] = useState<string | null>(null);
  const { submitState, setSubmitState } = useSubmitState();
  const [insertApp] = useInsertOrgApplicationMutation();

  const regionOptions: RegionOption[] = regions.map((region) => ({
    id: region.id,
    city: region.city,
    country: region.country.name,
    code: region.country.code,
    disabled: !region.active,
  }));
  const selectedRegion = regionOptions.find(
    (option) => option.id === selectedRegionId,
  );
  // Projects can share a name, but they'd look identical in every list.
  const nameTaken = org.apps.some(
    (app) => app.name.trim().toLowerCase() === name.trim().toLowerCase(),
  );

  const previewRegion =
    regionOptions.find((option) => option.id === hoveredRegionId) ??
    selectedRegion;

  async function handleSubmit(event: FormEvent) {
    event.preventDefault();

    setSubmitState({ error: null, loading: true });

    if (name.length < 1 || name.length > 32) {
      setSubmitState({
        error: Error('The project name must be between 1 and 32 characters'),
        loading: false,
      });
      return;
    }

    if (nameTaken) {
      setSubmitState({ error: null, loading: false });
      return;
    }

    const slug = slugify(name, { lower: true, strict: true });

    await execPromiseWithErrorToast(
      async () => {
        const { data } = await insertApp({
          variables: {
            app: {
              name,
              slug,
              organizationID: org.id,
              regionId: selectedRegionId,
            },
          },
        });
        if (data?.insertApp?.subdomain) {
          const { subdomain } = data.insertApp;
          analytics.track('Project Created', {
            projectName: name,
            projectSlug: slug,
            organizationId: org.id,
            organizationName: org.name,
            regionId: selectedRegionId,
            regionName: selectedRegion?.city,
          });

          // store the subdomain in session storage to indicate that the user has created a project
          sessionStorage.setItem('newProjectSubdomain', subdomain);
          await router.push(`/orgs/${org.slug}/projects/${subdomain}`);
        }
      },
      {
        loadingMessage: 'Creating the project...',
        // The provisioning screen says when the project is ready.
        errorMessage: getCreateProjectErrorMessage,
        onError: () => {
          setSubmitState({ error: null, loading: false });
        },
      },
    );
  }

  return (
    <div className="h-full overflow-auto">
      <div className="mx-auto flex w-full max-w-xl flex-col gap-6 px-5 pt-8 pb-16">
        <h1 className="font-semibold text-3xl">Create project</h1>

        <form
          onSubmit={handleSubmit}
          className="flex flex-col gap-6 rounded-lg border p-6"
        >
          <div className="flex flex-col gap-2">
            <Label htmlFor="name">Project name</Label>
            <Input
              id="name"
              autoComplete="off"
              placeholder="My project"
              value={name}
              aria-invalid={nameTaken}
              aria-describedby={nameTaken ? 'name-taken' : undefined}
              autoFocus
              onChange={(event) => {
                setSubmitState({ error: null, loading: false });
                setName(event.target.value);
              }}
            />
            {nameTaken && (
              <p id="name-taken" className="text-destructive text-sm">
                There&apos;s already a project called &quot;{name.trim()}&quot;
                in this organization. Pick a different name.
              </p>
            )}
          </div>

          <div className="flex flex-col gap-2">
            <div className="flex flex-col gap-0.5">
              <span id="region-label" className="font-medium text-sm">
                Region
              </span>
              <span className="text-muted-foreground text-sm">
                Where your project&apos;s servers run. Pick the one closest to
                most of your users.
              </span>
            </div>
            <div
              role="radiogroup"
              aria-labelledby="region-label"
              className="grid gap-2 sm:grid-cols-2"
            >
              {regionOptions.map((option) => (
                <RegionCard
                  key={option.id}
                  region={option}
                  selected={option.id === selectedRegionId}
                  onSelect={() => setSelectedRegionId(option.id)}
                  onHoverChange={(hovered) =>
                    setHoveredRegionId(hovered ? option.id : null)
                  }
                />
              ))}
            </div>

            {/* A little hello in the region's language, changes on hover. */}
            {previewRegion && (
              <p className="mt-2 flex items-center gap-2 text-muted-foreground text-sm">
                <span aria-hidden="true">
                  {getFlagEmoji(previewRegion.code)}
                </span>
                {getRegionGreeting(previewRegion.city)}
              </p>
            )}
          </div>

          {submitState.error && (
            <Alert variant="destructive">
              <AlertTitle>Error</AlertTitle>
              <AlertDescription>
                {getErrorMessage(submitState.error, 'application')}
              </AlertDescription>
            </Alert>
          )}

          <div className="flex justify-end gap-2">
            <Button
              type="button"
              variant="outline"
              onClick={() => router.push(`/orgs/${org.slug}/projects`)}
            >
              Cancel
            </Button>
            <ButtonWithLoading
              type="submit"
              loading={submitState.loading}
              disabled={nameTaken}
              id="create-app"
            >
              Create project
            </ButtonWithLoading>
          </div>
        </form>
      </div>
    </div>
  );
}

export default function NewProjectPage() {
  const { currentOrg, orgs, loading: loadingOrgs } = useOrgs();
  const { data, loading: loadingPlans, error } = usePrefetchNewAppQuery();

  if (error) {
    throw error;
  }

  if (loadingOrgs || loadingPlans || !data) {
    return (
      <Spinner size="medium" wrapperClassName="gap-2">
        Loading regions...
      </Spinner>
    );
  }

  const org = currentOrg || orgs[0];

  if (!org) {
    return (
      <Container>
        <div className="mx-auto my-64 max-w-3xl text-center">
          <h1 className="font-semibold text-6xl">Organization error</h1>
          <p className="mt-2 text-sm">
            There is no organization. You must create an organization before
            creating a project.
          </p>
        </div>
      </Container>
    );
  }

  const { regions } = data;
  const preSelectedRegion = regions.find((region) => region.active)!;

  return (
    <NewProjectPageContent
      regions={regions}
      org={org}
      preSelectedRegion={preSelectedRegion}
    />
  );
}

NewProjectPage.getLayout = function getLayout(page: ReactElement) {
  return (
    <AppLayout>
      <OrganizationScope>{page}</OrganizationScope>
    </AppLayout>
  );
};
