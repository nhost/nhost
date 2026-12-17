import { useRouter } from 'next/router';
import type { FormEvent } from 'react';
import { useState } from 'react';
import slugify from 'slugify';
import type { RegionOption } from '@/features/orgs/components/projects/RegionPicker';
import { getCreateProjectErrorMessage } from '@/features/orgs/utils/getCreateProjectErrorMessage';
import {
  type GetOrganizationsQuery,
  type PrefetchNewAppRegionsFragment,
  useInsertOrgApplicationMutation,
} from '@/generated/graphql';
import { useSubmitState } from '@/hooks/useSubmitState';
import { analytics } from '@/lib/segment';

interface NewAppPageProps {
  regions: PrefetchNewAppRegionsFragment[];
  org: GetOrganizationsQuery['organizations'][0];
}
function useFormState({ regions, org }: NewAppPageProps) {
  const router = useRouter();
  const [name, setName] = useState('');
  // Nothing picked up front: the user chooses where their project runs.
  const [selectedRegionId, setSelectedRegionId] = useState('');
  const [locating, setLocating] = useState(false);
  const [hoveredId, setHoveredId] = useState<string | null>(null);
  const { submitState, setSubmitState } = useSubmitState();
  const [insertApp] = useInsertOrgApplicationMutation();
  const [createdProjectUrl, setCreatedProjectUrl] = useState<string | null>(
    null,
  );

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
      setSubmitState({ error: null, loading: false });
      setLocating(false);
      setSelectedRegionId(id);
    },
    onHover: setHoveredId,
    disabled: submitState.loading,
  };

  return {
    router,
    name,
    setName,
    selectedRegionId,
    locating,
    setLocating,
    submitState,
    setSubmitState,
    insertApp,
    createdProjectUrl,
    setCreatedProjectUrl,
    selectedRegion,
    nameTaken,
    pickerProps,
    org,
  };
}
function useSubmitProject(state: ReturnType<typeof useFormState>) {
  const {
    name,
    setLocating,
    setSubmitState,
    nameTaken,
    insertApp,
    org,
    selectedRegionId,
  } = state;
  return async function handleSubmit(event: FormEvent) {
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

    let subdomain: string;
    try {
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
      if (!data?.insertApp?.subdomain) {
        throw new Error('Project creation returned no subdomain.');
      }
      subdomain = data.insertApp.subdomain;
    } catch (error) {
      const cause = error instanceof Error ? error : new Error();
      setSubmitState({
        error: new Error(getCreateProjectErrorMessage(cause), { cause }),
        loading: false,
      });
      return;
    }

    await openProject(state, slug, subdomain);
  };
}
async function openProject(
  state: ReturnType<typeof useFormState>,
  slug: string,
  subdomain: string,
) {
  const {
    name,
    org,
    selectedRegionId,
    selectedRegion,
    router,
    setCreatedProjectUrl,
  } = state;
  const projectUrl = `/orgs/${org.slug}/projects/${subdomain}`;
  try {
    analytics.track('Project Created', {
      projectName: name,
      projectSlug: slug,
      organizationId: org.id,
      organizationName: org.name,
      regionId: selectedRegionId,
      regionName: selectedRegion?.city,
    });
    sessionStorage.setItem('newProjectSubdomain', subdomain);
    if (await router.push(projectUrl)) {
      return;
    }
  } catch (error) {
    console.error('Could not open the newly created project.', error);
  }

  // The insert succeeded. Offer a link instead of allowing a second insert.
  setCreatedProjectUrl(projectUrl);
}
export function useNewProjectForm(props: NewAppPageProps) {
  const state = useFormState(props);
  const handleSubmit = useSubmitProject(state);
  return { ...state, handleSubmit };
}
