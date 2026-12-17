import Image from 'next/image';
import { useRouter } from 'next/router';
import type { FormEvent, ReactElement } from 'react';
import { useState } from 'react';
import slugify from 'slugify';
import { AppLayout } from '@/components/layout/AppLayout';
import { Container } from '@/components/layout/Container';
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/v3/alert';
import { ButtonWithLoading } from '@/components/ui/v3/button';
import { Input } from '@/components/ui/v3/input';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/v3/select';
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
import { getErrorMessage } from '@/utils/getErrorMessage';

interface NewAppPageProps {
  regions: PrefetchNewAppRegionsFragment[];
  orgs: GetOrganizationsQuery['organizations'];
  preSelectedOrg: GetOrganizationsQuery['organizations'][0];
  preSelectedRegion: PrefetchNewAppRegionsFragment;
}

type OpenSelect = 'organization' | 'region' | null;

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export function NewProjectPageContent({
  regions,
  orgs,
  preSelectedOrg,
  preSelectedRegion,
}: NewAppPageProps) {
  const router = useRouter();

  // form
  const [name, setName] = useState('');

  const [selectedOrg, setSelectedOrg] = useState({
    id: preSelectedOrg.id,
    name: preSelectedOrg.name,
    disabled: false,
    slug: preSelectedOrg.slug,
  });

  const [selectedRegion, setSelectedRegion] = useState({
    id: preSelectedRegion.id,
    name: preSelectedRegion.city,
    disabled: false,
    code: preSelectedRegion.country.code,
  });

  const [openSelect, setOpenSelect] = useState<OpenSelect>(null);

  const { submitState, setSubmitState } = useSubmitState();

  const [insertApp] = useInsertOrgApplicationMutation();

  // options
  const orgOptions = orgs.map((org) => ({
    id: org.id,
    name: `${org.name}`,
    disabled: false,
    slug: org.slug,
  }));

  const regionOptions = regions.map((region) => ({
    id: region.id,
    name: region.city,
    code: region.country.code,
    country: region.country.name,
    active: region.active,
    disabled: !region.active,
  }));

  async function handleCreateProject(event: FormEvent) {
    event.preventDefault();

    setSubmitState({
      error: null,
      loading: true,
    });

    if (name.length < 1 || name.length > 32) {
      setSubmitState({
        error: Error('The project name must be between 1 and 32 characters'),
        loading: false,
      });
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
              organizationID: selectedOrg.id,
              regionId: selectedRegion.id,
            },
          },
        });
        if (data?.insertApp?.subdomain) {
          const { subdomain } = data.insertApp;
          analytics.track('Project Created', {
            projectName: name,
            projectSlug: slug,
            organizationId: selectedOrg.id,
            organizationName: selectedOrg.name,
            regionId: selectedRegion.id,
            regionName: selectedRegion.name,
          });

          // store the subdomain in session storage to indicate that the user has created a project
          sessionStorage.setItem('newProjectSubdomain', subdomain);
          await router.push(`/orgs/${selectedOrg.slug}/projects/${subdomain}`);
        }
      },
      {
        loadingMessage: 'Creating the project...',
        successMessage: 'The project has been created successfully.',
        errorMessage: getCreateProjectErrorMessage,
        onError: () => {
          setSubmitState({
            error: null,
            loading: false,
          });
        },
      },
    );
  }

  async function handleSubmit(event: FormEvent) {
    event.preventDefault();
    handleCreateProject(event);
  }

  if (!selectedOrg) {
    return (
      <Container>
        <div className="mx-auto my-64 max-w-full subpixel-antialiased">
          <div className="relative transform">
            <div className="mx-auto max-w-3xl text-center">
              <h1 className="text-center font-semibold text-6xl">
                Organization Error
              </h1>
              <p className="mt-2 text-sm">
                There is no organization. You must create an organization before
                creating a project.
              </p>
            </div>
          </div>
        </div>
      </Container>
    );
  }

  return (
    <Container>
      <form onSubmit={handleSubmit}>
        <div className="mx-auto grid max-w-[760px] grid-flow-row gap-4 py-6 sm:py-14">
          <h1 className="font-medium text-2xl">New Project</h1>

          <div className="grid grid-flow-row gap-4">
            <div className="grid gap-1 sm:grid-cols-8 sm:items-center sm:gap-4 sm:py-3">
              <label
                htmlFor="name"
                className="font-medium text-sm+ sm:col-span-2"
              >
                Project Name
              </label>
              <Input
                id="name"
                autoComplete="off"
                placeholder="Project Name"
                wrapperClassName="sm:col-span-6"
                onChange={(event) => {
                  setSubmitState({
                    error: null,
                    loading: false,
                  });
                  setName(event.target.value);
                }}
                value={name}
                autoFocus
              />
            </div>

            <div className="grid gap-1 sm:grid-cols-8 sm:items-center sm:gap-4 sm:py-3">
              <label
                htmlFor="organization"
                className="font-medium text-sm+ sm:col-span-2"
              >
                Organization
              </label>
              <Select
                value={selectedOrg.id}
                open={openSelect === 'organization'}
                onOpenChange={(open) => {
                  if (open) {
                    setOpenSelect('organization');
                    return;
                  }

                  setOpenSelect((current) =>
                    current === 'organization' ? null : current,
                  );
                }}
                onValueChange={(value) => {
                  const orgInList = orgs.find(({ id }) => id === value)!;

                  setSelectedOrg({
                    id: orgInList.id,
                    name: orgInList.name,
                    disabled: false,
                    slug: orgInList.slug,
                  });
                  setOpenSelect(null);
                }}
              >
                <SelectTrigger
                  id="organization"
                  className="sm:col-span-6"
                  onPointerDownCapture={() => {
                    setOpenSelect((current) =>
                      current === 'region' ? null : current,
                    );
                  }}
                >
                  <SelectValue placeholder="Select an organization">
                    {selectedOrg.name}
                  </SelectValue>
                </SelectTrigger>
                <SelectContent className="z-[10000]">
                  {orgOptions.map((option) => (
                    <SelectItem
                      value={option.id}
                      key={option.id}
                      textValue={option.name}
                    >
                      <span className="inline-flex items-center gap-2">
                        <span className="inline-block h-6 w-6 overflow-hidden rounded-md">
                          <Image
                            src="/logos/new.svg"
                            alt="Nhost Logo"
                            width={24}
                            height={24}
                          />
                        </span>

                        <span>{option.name}</span>
                      </span>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className="grid gap-1 sm:grid-cols-8 sm:items-center sm:gap-4 sm:py-3">
              <label
                htmlFor="region"
                className="font-medium text-sm+ sm:col-span-2"
              >
                Region
              </label>
              <Select
                value={selectedRegion.id}
                open={openSelect === 'region'}
                onOpenChange={(open) => {
                  if (open) {
                    setOpenSelect('region');
                    return;
                  }

                  setOpenSelect((current) =>
                    current === 'region' ? null : current,
                  );
                }}
                onValueChange={(value) => {
                  const regionInList = regions.find(({ id }) => id === value)!;
                  setSelectedRegion({
                    id: regionInList.id,
                    name: regionInList.city,
                    disabled: false,
                    code: regionInList.country.code,
                  });
                  setOpenSelect(null);
                }}
              >
                <SelectTrigger
                  id="region"
                  className="sm:col-span-6 [&>span]:line-clamp-none"
                  onPointerDownCapture={() => {
                    setOpenSelect((current) =>
                      current === 'organization' ? null : current,
                    );
                  }}
                >
                  <SelectValue placeholder="Select Region">
                    <span className="flex min-w-0 items-center gap-3">
                      <Image
                        src={`/assets/flags/${selectedRegion.code}.svg`}
                        alt={`${selectedRegion.name} country flag`}
                        width={16}
                        height={12}
                      />
                      <span className="truncate">{selectedRegion.name}</span>
                    </span>
                  </SelectValue>
                </SelectTrigger>
                <SelectContent className="z-[10000]">
                  {regionOptions.map((option) => (
                    <SelectItem
                      value={option.id}
                      key={option.id}
                      textValue={option.name}
                      disabled={option.disabled}
                      className="py-2 [&>span:last-child]:block [&>span:last-child]:w-full"
                    >
                      <span className="grid w-full grid-cols-[auto_minmax(0,1fr)_auto] grid-rows-2 items-center gap-x-3">
                        <span className="row-span-2 flex">
                          <Image
                            src={`/assets/flags/${option.code}.svg`}
                            alt={`${option.country} country flag`}
                            width={16}
                            height={12}
                          />
                        </span>

                        <span className="col-start-2 row-start-1 truncate font-medium text-sm leading-5">
                          {option.name}
                        </span>

                        <span className="col-start-2 row-start-2 truncate text-muted-foreground text-xs leading-4">
                          {option.country}
                        </span>

                        {option.disabled && (
                          <span className="col-start-3 row-span-2 row-start-1 self-center pl-4 text-muted-foreground text-xs">
                            Disabled
                          </span>
                        )}
                      </span>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          {submitState.error && (
            <Alert variant="destructive" className="text-left">
              <AlertTitle>Error</AlertTitle>
              <AlertDescription>
                {submitState.error &&
                  getErrorMessage(submitState.error, 'application')}
              </AlertDescription>
            </Alert>
          )}

          <div className="flex justify-end">
            <ButtonWithLoading
              type="submit"
              size="sm"
              loading={submitState.loading}
              id="create-app"
            >
              Create Project
            </ButtonWithLoading>
          </div>
        </div>
      </form>
    </Container>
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

  const { regions } = data;

  // get pre-selected organization
  // use query param to get organization or just pick first organization
  const preSelectedOrg = currentOrg || orgs[0];
  const preSelectedRegion = regions.find((region) => region.active)!;

  return (
    <div className="flex h-full w-full items-start justify-center p-4">
      <div className="flex w-full max-w-4xl flex-col items-center justify-center space-y-8 overflow-hidden rounded-md">
        <NewProjectPageContent
          regions={regions}
          orgs={orgs}
          preSelectedOrg={preSelectedOrg}
          preSelectedRegion={preSelectedRegion}
        />
      </div>
    </div>
  );
}

NewProjectPage.getLayout = function getLayout(page: ReactElement) {
  return (
    <AppLayout>
      <OrganizationScope>{page}</OrganizationScope>
    </AppLayout>
  );
};
