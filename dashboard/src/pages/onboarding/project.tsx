import { zodResolver } from '@hookform/resolvers/zod';
import Image from 'next/image';
import { useRouter } from 'next/router';
import type { ReactElement } from 'react';
import { useEffect, useState } from 'react';
import { useForm } from 'react-hook-form';
import slugify from 'slugify';
import { z } from 'zod';
import { Container } from '@/components/layout/Container';
import { StandaloneLayout } from '@/components/layout/StandaloneLayout';
import { ButtonWithLoading } from '@/components/ui/v3/button';
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/v3/form';
import { Input } from '@/components/ui/v3/input';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/v3/select';
import { Spinner } from '@/components/ui/v3/spinner';
import { AuthGuard } from '@/features/orgs/guards/AuthGuard';
import { useOrgs } from '@/features/orgs/projects/hooks/useOrgs';
import { execPromiseWithErrorToast } from '@/features/orgs/utils/execPromiseWithErrorToast';
import { getCreateProjectErrorMessage } from '@/features/orgs/utils/getCreateProjectErrorMessage';
import {
  useInsertOrgApplicationMutation,
  usePrefetchNewAppQuery,
} from '@/generated/graphql';
import { useUserData } from '@/hooks/useUserData';
import { analytics } from '@/lib/segment';
import { isNotEmptyValue } from '@/lib/utils';

const projectSchema = z.object({
  organizationId: z.string().min(1, 'Please select an organization'),
  projectName: z
    .string()
    .min(1, 'Project name is required')
    .max(32, 'Project name must be 32 characters or less'),
  regionId: z.string().min(1, 'Please select a region'),
});

type ProjectFormData = z.infer<typeof projectSchema>;

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function OnboardingProjectPage() {
  const router = useRouter();
  const user = useUserData();
  const [isRegionIdNotSet, setIsRegionIdNotSet] = useState(true);
  const { orgs, loading: loadingOrgs } = useOrgs();
  const { data: regionsData, loading: loadingRegions } = usePrefetchNewAppQuery(
    {
      skip: !user,
    },
  );
  const [insertApp] = useInsertOrgApplicationMutation();
  const form = useForm<ProjectFormData>({
    resolver: zodResolver(projectSchema),
    defaultValues: {
      organizationId: '',
      projectName: '',
      regionId: '',
    },
  });

  const selectedOrg =
    orgs?.find((org) => org.id === form.watch('organizationId')) || null;

  useEffect(() => {
    if (orgs?.length > 0 && !form.getValues('organizationId')) {
      form.setValue('organizationId', orgs[0].id);
    }
  }, [orgs, form]);
  useEffect(() => {
    if (
      isNotEmptyValue(regionsData?.regions?.length) &&
      !form.getValues('regionId')
    ) {
      const activeRegion = regionsData.regions.find((region) => region.active);
      if (activeRegion) {
        form.setValue('regionId', activeRegion.id);
        //NOTE: This is a workaround, sometimes the page would not rerender after setting the regionId.
        setIsRegionIdNotSet(false);
      }
    }
  }, [regionsData, form]);

  const onSubmit = async (data: ProjectFormData) => {
    if (!selectedOrg) {
      return;
    }

    const slug = slugify(data.projectName, { lower: true, strict: true });

    await execPromiseWithErrorToast(
      async () => {
        const response = await insertApp({
          variables: {
            app: {
              name: data.projectName,
              slug,
              organizationID: data.organizationId,
              regionId: data.regionId,
            },
          },
        });
        const subdomain = response?.data?.insertApp?.subdomain;

        if (isNotEmptyValue(subdomain)) {
          const metadata = localStorage.getItem('metadata');
          const parsedMetadata = metadata ? JSON.parse(metadata) : {};

          // we only track here if it is a starter org
          // this is because in case of a paid org, we track the org creation in the verify page
          if (selectedOrg?.plan?.name === 'Starter') {
            analytics.track('Organization Created', {
              organizationId: selectedOrg.id,
              organizationSlug: selectedOrg.slug,
              organizationName: selectedOrg.name,
              organizationPlan: selectedOrg.plan.name,
              organizationOwnerId: user?.id,
              organizationOwnerEmail: user?.email,
              organizationMetadata: parsedMetadata,
              isOnboarding: true,
            });
          }

          analytics.track('Project Created', {
            projectName: data.projectName,
            projectSlug: slug,
            organizationId: selectedOrg?.id,
            organizationName: selectedOrg?.name,
            regionId: data.regionId,
            isOnboarding: true,
          });
          // clear onboarding flow and redirect to project dashboard
          sessionStorage.removeItem('onboarding');
          // store the subdomain in session storage to indicate that the user has created a project
          sessionStorage.setItem('newProjectSubdomain', subdomain);
          router.push(`/orgs/${selectedOrg?.slug}/projects/${subdomain}`);
        }
      },
      {
        loadingMessage: 'Creating your project...',
        successMessage: 'Project created successfully!',
        errorMessage: getCreateProjectErrorMessage,
      },
    );
  };

  if (loadingOrgs || loadingRegions || isRegionIdNotSet) {
    return (
      <Container>
        <div className="flex h-screen items-center justify-center">
          <Spinner />
        </div>
      </Container>
    );
  }

  return (
    <Container rootClassName="h-full">
      <div className="mx-auto max-w-2xl py-12">
        <div className="mb-8 flex items-center justify-center">
          <div className="flex items-center space-x-4">
            <div className="flex h-8 w-8 items-center justify-center rounded-full bg-green-600 font-medium text-sm text-white">
              ✓
            </div>
            <div className="h-1 w-16 bg-green-600" />

            {selectedOrg?.plan?.name !== 'Starter' ? (
              <>
                <div className="flex h-8 w-8 items-center justify-center rounded-full bg-green-600 font-medium text-sm text-white">
                  ✓
                </div>
                <div className="h-1 w-16 bg-green-600" />
                <div className="flex h-8 w-8 items-center justify-center rounded-full bg-primary font-medium text-primary-foreground text-sm">
                  3
                </div>
              </>
            ) : (
              <div className="flex h-8 w-8 items-center justify-center rounded-full bg-primary font-medium text-primary-foreground text-sm">
                2
              </div>
            )}
          </div>
        </div>

        <div className="rounded-lg border border-border p-6 shadow-sm">
          <div className="mb-6 text-center">
            <h2 className="mb-2 font-bold text-2xl">
              Create Your First Project
            </h2>
            <p className="text-muted-foreground">
              Projects contain your backend services, database, and APIs
            </p>
          </div>
          <div>
            <Form {...form}>
              <form
                onSubmit={form.handleSubmit(onSubmit)}
                className="space-y-6"
              >
                <FormField
                  control={form.control}
                  name="organizationId"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>Organization</FormLabel>
                      <Select
                        onValueChange={field.onChange}
                        value={field.value}
                      >
                        <FormControl>
                          <SelectTrigger>
                            <SelectValue placeholder="Select an organization" />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          {orgs?.map((org) => (
                            <SelectItem key={org.id} value={org.id}>
                              <div className="flex items-center space-x-3">
                                <Image
                                  src="/logos/new.svg"
                                  alt="Organization"
                                  width={16}
                                  height={16}
                                />
                                <span className="font-medium">{org.name}</span>
                                <span className="text-muted-foreground text-xs">
                                  ({org.plan?.name} plan)
                                </span>
                              </div>
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name="projectName"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>Project Name</FormLabel>
                      <FormControl>
                        <Input
                          placeholder="My awesome project"
                          autoFocus
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name="regionId"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>Region</FormLabel>
                      <Select
                        onValueChange={field.onChange}
                        value={field.value}
                      >
                        <FormControl>
                          <SelectTrigger>
                            <SelectValue placeholder="Select a region" />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          {regionsData?.regions?.map((region) => (
                            <SelectItem
                              key={region.id}
                              value={region.id}
                              disabled={!region.active}
                            >
                              <div className="flex items-center space-x-3">
                                <Image
                                  src={`/assets/flags/${region.country.code}.svg`}
                                  alt={`${region.country.name} flag`}
                                  width={16}
                                  height={12}
                                />
                                <span>
                                  {region.city}, {region.country.name}
                                  {!region.active && ' (Disabled)'}
                                </span>
                              </div>
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <div className="flex justify-end">
                  <ButtonWithLoading
                    type="submit"
                    loading={form.formState.isSubmitting}
                    className="w-full sm:w-auto"
                  >
                    {form.formState.isSubmitting
                      ? 'Creating Project...'
                      : 'Create Project'}
                  </ButtonWithLoading>
                </div>
              </form>
            </Form>
          </div>
        </div>
      </div>
    </Container>
  );
}

OnboardingProjectPage.getLayout = function getLayout(page: ReactElement) {
  return (
    <StandaloneLayout title="Onboarding - Create Project">
      <AuthGuard>{page}</AuthGuard>
    </StandaloneLayout>
  );
};
