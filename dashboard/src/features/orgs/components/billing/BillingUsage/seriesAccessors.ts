import type { SeriesAccessors } from '@/features/orgs/projects/common/metrics/types';
import { colorForProject } from './utils/colorForProject';
import { shortenProjectID } from './utils/shortenProjectID';

export const BILLING_USAGE_SERIES_ACCESSORS: SeriesAccessors = {
  keyFor: (labels) => `project-${labels.projectID}`,
  labelFor: (key, labels) =>
    labels.projectKind === 'deleted'
      ? `Deleted · ${shortenProjectID(labels.projectID)}`
      : (labels.projectName ?? key),
  colorFor: (_key, labels) => colorForProject(labels),
};
