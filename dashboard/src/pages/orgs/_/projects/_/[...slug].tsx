import type { ReactElement } from 'react';
import { SelectOrgAndProject } from '@/components/common/SelectOrgAndProject';
import { StandaloneLayout } from '@/components/layout/StandaloneLayout';

export default function OrganizationAndProject() {
  return <SelectOrgAndProject />;
}

OrganizationAndProject.getLayout = function getLayout(page: ReactElement) {
  return <StandaloneLayout title="Select a Project">{page}</StandaloneLayout>;
};
