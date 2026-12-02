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
import {
  RegionLabel,
  type RegionOption,
  RegionPicker,
} from '@/features/orgs/projects/common/components/RegionPicker';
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
import { getErrorMessage } from '@/utils/getErrorMessage';

interface NewAppPageProps {
  regions: PrefetchNewAppRegionsFragment[];
  org: GetOrganizationsQuery['organizations'][0];
}

// TEMPORARY, see the note where it's used.
const PREVIEW_REGIONS: RegionOption[] = [
  {
    id: 'preview-aragon',
    city: 'Aragón',
    country: 'Spain',
    code: 'ES',
    disabled: false,
  },
  {
    id: 'preview-montreal',
    city: 'Montreal',
    country: 'Canada',
    code: 'CA',
    disabled: false,
  },
  {
    id: 'preview-mumbai',
    city: 'Mumbai',
    country: 'India',
    code: 'IN',
    disabled: false,
  },
  {
    id: 'preview-oregon',
    city: 'Oregon',
    country: 'United States of America',
    code: 'US',
    disabled: false,
  },
  {
    id: 'preview-sao-paulo',
    city: 'São Paulo',
    country: 'Brazil',
    code: 'BR',
    disabled: false,
  },
  {
    id: 'preview-stockholm',
    city: 'Stockholm',
    country: 'Sweden',
    code: 'SE',
    disabled: false,
  },
  {
    id: 'preview-sydney',
    city: 'Sydney',
    country: 'Australia',
    code: 'AU',
    disabled: false,
  },
];

/**
 * New project in the current organization: a name and a region. There's no
 * organization picker, a project is always created where the user is.
 */
export function NewProjectPageContent({ regions, org }: NewAppPageProps) {
  const router = useRouter();
  const [name, setName] = useState('');
  // Nothing picked up front: the user chooses where their project runs.
  const [selectedRegionId, setSelectedRegionId] = useState('');
  const { submitState, setSubmitState } = useSubmitState();
  const [insertApp] = useInsertOrgApplicationMutation();

  const regionOptions: RegionOption[] = regions.map((region) => ({
    id: region.id,
    city: region.city,
    country: region.country.name,
    code: region.country.code,
    disabled: !region.active,
  }));
  // TEMPORARY, local design preview only, remove before committing: the live
  // regions staging doesn't have, so the map can be seen with all of them.
  if (process.env.NODE_ENV === 'development') {
    for (const preview of PREVIEW_REGIONS) {
      if (!regionOptions.some((option) => option.city === preview.city)) {
        regionOptions.push(preview);
      }
    }
  }
  const selectedRegion = regionOptions.find(
    (option) => option.id === selectedRegionId,
  );
  // Projects can share a name, but they'd look identical in every list.
  const nameTaken = org.apps.some(
    (app) => app.name.trim().toLowerCase() === name.trim().toLowerCase(),
  );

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
      <div className="mx-auto flex w-full max-w-page flex-col gap-6 px-5 py-8">
        <h1 className="font-semibold text-3xl">Create project</h1>

        <form
          onSubmit={handleSubmit}
          className="flex flex-col gap-6 rounded-lg border p-6"
        >
          <div className="grid gap-6 sm:grid-cols-2">
            <div className="flex flex-col gap-2">
              <Label htmlFor="name">Project name</Label>
              <Input
                id="name"
                autoComplete="off"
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
                <Alert id="name-taken" variant="destructive" className="mt-1">
                  <AlertDescription>
                    There&apos;s already a project called &quot;{name.trim()}
                    &quot; in this organization. Pick a different name.
                  </AlertDescription>
                </Alert>
              )}
            </div>

            {/* Appears once a pin is picked. Phones show it in the dropdown. */}
            {selectedRegion && (
              <div className="hidden flex-col gap-2 sm:flex">
                <span className="font-medium text-sm">Selected region</span>
                <div className="flex h-9 items-center truncate text-sm">
                  <RegionLabel region={selectedRegion} />
                </div>
              </div>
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
            <RegionPicker
              regions={regionOptions}
              selectedId={selectedRegionId}
              onSelect={setSelectedRegionId}
              labelledBy="region-label"
            />
          </div>

          {submitState.error && (
            <Alert variant="destructive">
              <AlertTitle>Error</AlertTitle>
              <AlertDescription>
                {getErrorMessage(submitState.error, 'application')}
              </AlertDescription>
            </Alert>
          )}

          <div className="flex justify-end">
            <div className="flex gap-2">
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
                disabled={!name.trim() || !selectedRegionId || nameTaken}
                id="create-app"
              >
                Create project
              </ButtonWithLoading>
            </div>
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

  return <NewProjectPageContent regions={regions} org={org} />;
}

NewProjectPage.getLayout = function getLayout(page: ReactElement) {
  return (
    <AppLayout>
      <OrganizationScope>{page}</OrganizationScope>
    </AppLayout>
  );
};
