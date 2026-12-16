import type { ReactElement } from 'react';
import { SelectOrgAndProject } from '@/components/common/SelectOrgAndProject';
import { StandaloneLayout } from '@/components/layout/StandaloneLayout';

export default function SelectOrganizationAndProject() {
  return <SelectOrgAndProject />;
}

SelectOrganizationAndProject.getLayout = function getLayout(
  page: ReactElement,
) {
  return <StandaloneLayout title="Select a Project">{page}</StandaloneLayout>;
};
