import { LayoutGrid } from 'lucide-react';
import Link from 'next/link';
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
  RegionCardGroups,
  RegionGlobe,
  type RegionOption,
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
import { ApplicationStatus } from '@/types/application';
import { getErrorMessage } from '@/utils/getErrorMessage';

interface NewAppPageProps {
  regions: PrefetchNewAppRegionsFragment[];
  org: GetOrganizationsQuery['organizations'][0];
}

/**
 * Free organizations can run one project at a time (the backend refuses a
 * second live one). Shown instead of the form, so nobody fills it in only to
 * be stopped at the end.
 */
function FreeProjectLimit({
  org,
  liveProject,
}: {
  org: GetOrganizationsQuery['organizations'][0];
  liveProject: GetOrganizationsQuery['organizations'][0]['apps'][0];
}) {
  return (
    <div className="flex h-full items-center justify-center overflow-auto px-5 py-8">
      <div className="flex max-w-lg flex-col items-center gap-6 text-center">
        <LayoutGrid className="size-12 text-primary" strokeWidth={1.75} />
        <div className="flex flex-col gap-2">
          <h1 className="font-medium text-2xl">
            Your {org.plan.name} project limit is reached
          </h1>
          <p className="text-muted-foreground">
            You can have one live project at a time on the {org.plan.name} plan.
            Pause or delete{' '}
            <Link
              href={`/orgs/${org.slug}/projects/${liveProject.subdomain}`}
              className="font-medium text-foreground underline-offset-4 hover:underline"
            >
              {liveProject.name}
            </Link>{' '}
            to create another, or upgrade to run both at once.
          </p>
        </div>
        <Button asChild>
          <Link href={`/orgs/${org.slug}/billing?openUpgradeModal=true`}>
            Upgrade organization
          </Link>
        </Button>
      </div>
    </div>
  );
}

/**
 * New project in the current organization: a name and a region. There's no
 * organization picker, a project is always created where the user is.
 */
export function NewProjectPageContent({ regions, org }: NewAppPageProps) {
  const router = useRouter();
  const [name, setName] = useState('');
  // Nothing picked up front: the user chooses where their project runs.
  const [selectedRegionId, setSelectedRegionId] = useState('');
  const [locating, setLocating] = useState(false);
  const [hoveredId, setHoveredId] = useState<string | null>(null);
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

  const pickerProps = {
    regions: regionOptions,
    selectedId: selectedRegionId,
    hoveredId,
    onSelect: (id: string) => {
      setLocating(false);
      setSelectedRegionId(id);
    },
    onHover: setHoveredId,
    disabled: submitState.loading,
  };

  async function handleSubmit(event: FormEvent) {
    event.preventDefault();

    setLocating(false);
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

  // Same check as the backend: a free plan with a project already live.
  const liveProject = org.plan.isFree
    ? org.apps.find((app) => app.desiredState === ApplicationStatus.Live)
    : undefined;
  if (liveProject) {
    return <FreeProjectLimit org={org} liveProject={liveProject} />;
  }

  return (
    <div className="h-full overflow-auto">
      <div className="mx-auto flex w-full max-w-page flex-col gap-6 px-5 py-8">
        <h1 className="font-normal text-3xl">Create project</h1>

        <form
          onSubmit={handleSubmit}
          className="flex flex-col gap-6 rounded-lg border p-6"
        >
          <div className="grid gap-6 lg:grid-cols-[minmax(0,5fr)_minmax(0,6fr)] [@media(pointer:coarse)]:grid-cols-1">
            {/* Left: name and region cards */}
            <div className="flex flex-col gap-6">
              <div className="flex flex-col gap-2">
                <Label htmlFor="name">Project name</Label>
                <Input
                  id="name"
                  autoComplete="off"
                  autoCorrect="off"
                  autoCapitalize="off"
                  spellCheck={false}
                  autoFocus
                  value={name}
                  disabled={submitState.loading}
                  aria-invalid={nameTaken}
                  aria-describedby={nameTaken ? 'name-taken' : undefined}
                  onChange={(event) => {
                    setSubmitState({ error: null, loading: false });
                    setName(event.target.value);
                  }}
                />
                {nameTaken && (
                  <Alert id="name-taken" variant="destructive" className="mt-1">
                    <AlertDescription>
                      There&apos;s already a project called &quot;
                      {name.trim()}&quot; in this organization. Pick a different
                      name.
                    </AlertDescription>
                  </Alert>
                )}
              </div>

              {/* Centered in the height left under the name, so the list
                  lines up with the globe when the globe is taller. */}
              <div className="flex flex-1 flex-col justify-center gap-3">
                <div className="flex flex-col gap-0.5">
                  <span id="region-label" className="font-medium text-sm">
                    Region
                  </span>
                  <span className="text-muted-foreground text-sm">
                    Where your project&apos;s servers run. Pick the one closest
                    to most of your users.
                  </span>
                </div>
                <RegionCardGroups {...pickerProps} />
              </div>
            </div>
            <div className="hidden items-center lg:flex [@media(pointer:coarse)]:hidden">
              <RegionGlobe
                {...pickerProps}
                locating={locating}
                onLocatingChange={setLocating}
              />
            </div>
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
                disabled={submitState.loading}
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
  const { currentOrg: org, loading: loadingOrgs, refreshing } = useOrgs();
  const { data, loading: loadingPlans, error } = usePrefetchNewAppQuery();

  if (error) {
    throw error;
  }

  if (loadingOrgs || (!org && refreshing) || loadingPlans || !data) {
    return (
      // Centered in the page, not stuck at the top under the header.
      <Spinner size="medium" wrapperClassName="h-full gap-2">
        {org ? 'Loading regions...' : 'Loading organization...'}
      </Spinner>
    );
  }

  if (!org) {
    return (
      <Container>
        <div className="mx-auto my-64 max-w-3xl text-center">
          <h1 className="font-semibold text-6xl">Organization error</h1>
          <p className="mt-2 text-sm">
            Could not find this organization. Check the URL or select another
            organization.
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
