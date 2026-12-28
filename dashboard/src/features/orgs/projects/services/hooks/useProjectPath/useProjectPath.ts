import { useRouter } from 'next/router';
import { getSingleQueryParam } from '@/utils/getSingleQueryParam';

export default function useProjectPath() {
  const { query } = useRouter();
  const subdomain = getSingleQueryParam(query.appSubdomain);
  return {
    subdomain,
    projectPath: `/orgs/${getSingleQueryParam(query.orgSlug)}/projects/${subdomain}`,
  };
}
