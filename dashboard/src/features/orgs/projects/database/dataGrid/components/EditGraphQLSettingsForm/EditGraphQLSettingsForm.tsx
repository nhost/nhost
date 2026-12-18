import { useRouter } from 'next/router';
import { Button } from '@/components/ui/v3/button';
import { useGetMetadataResourceVersion } from '@/features/orgs/projects/common/hooks/useGetMetadataResourceVersion';
import { executeWithProjectToast } from '@/features/orgs/projects/common/utils/executeWithProjectToast';
import { useIsTrackedTable } from '@/features/orgs/projects/database/dataGrid/hooks/useIsTrackedTable';
import { useSetTableTrackingMutation } from '@/features/orgs/projects/database/dataGrid/hooks/useSetTableTrackingMutation';
import type { TableLikeObjectType } from '@/features/orgs/projects/database/dataGrid/types/dataBrowser';
import {
  getCapitalizedTableLikeObjectTypeLabel,
  getTableLikeObjectTypeLabel,
} from '@/features/orgs/projects/database/dataGrid/utils/getTableLikeObjectTypeLabel/getTableLikeObjectTypeLabel';
import { ColumnsNameCustomizationSection } from './sections/ColumnsNameCustomizationSection';
import { ComputedFieldsSection } from './sections/ComputedFieldsSection';
import { CustomGraphQLRootFieldsSection } from './sections/CustomGraphQLRootFieldsSection';
import { SetIsEnumSection } from './sections/SetIsEnumSection';
import { TrackUntrackSection } from './sections/TrackUntrackSection';

export interface EditGraphQLSettingsFormProps {
  /**
   * Function to be called when the form is closed.
   */
  onCancel?: (event?: unknown) => void;
  /**
   * Schema where the table is located.
   */
  schema: string;
  /**
   * Table's name that is being edited/viewed.
   */
  tableName: string;
  /**
   * Type of database object that is being tracked/untracked.
   */
  objectType?: TableLikeObjectType;
}

// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function EditGraphQLSettingsForm({
  onCancel,
  objectType,
  schema,
  tableName,
}: EditGraphQLSettingsFormProps) {
  const { query } = useRouter();
  const { dataSourceSlug } = query;

  const { data: isTracked } = useIsTrackedTable({
    dataSource: dataSourceSlug as string,
    schema,
    tableName,
  });

  const { data: resourceVersion } = useGetMetadataResourceVersion();

  const { mutateAsync: setTableTracking, isPending: isTrackingPending } =
    useSetTableTrackingMutation();

  async function handleTrackToggle() {
    const tracked = !isTracked;
    const action = tracked ? 'track' : 'untrack';
    const objectLabel = getTableLikeObjectTypeLabel(objectType);
    const capitalizedObjectLabel =
      getCapitalizedTableLikeObjectTypeLabel(objectType);

    await executeWithProjectToast(
      async () => {
        await setTableTracking({
          tracked,
          resourceVersion,
          args: {
            source: dataSourceSlug as string,
            table: { name: tableName, schema },
          },
        });
      },
      {
        loadingMessage: `${
          tracked ? 'Tracking' : 'Untracking'
        } ${objectLabel}...`,
        successMessage: `${capitalizedObjectLabel} ${action}ed successfully.`,
        errorMessage: `Failed to ${action} ${objectLabel}.`,
      },
    );
  }

  const isUntracked = !isTracked;

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden">
      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto pb-4">
        <TrackUntrackSection
          isTracked={isTracked}
          isPending={isTrackingPending}
          onTrackToggle={handleTrackToggle}
        />

        <ColumnsNameCustomizationSection
          disabled={isTrackingPending}
          isUntracked={isUntracked}
          schema={schema}
          tableName={tableName}
        />
        <CustomGraphQLRootFieldsSection
          disabled={isTrackingPending}
          isUntracked={isUntracked}
          schema={schema}
          tableName={tableName}
        />
        <SetIsEnumSection
          disabled={isTrackingPending}
          isUntracked={isUntracked}
          schema={schema}
          tableName={tableName}
        />
        <ComputedFieldsSection
          disabled={isTrackingPending}
          isUntracked={isUntracked}
          schema={schema}
          tableName={tableName}
        />
      </div>

      <div className="grid flex-shrink-0 grid-flow-col justify-between gap-3 border-t-1 px-6 py-3">
        <Button variant="outline" color="secondary" onClick={onCancel}>
          Back
        </Button>
      </div>
    </div>
  );
}
