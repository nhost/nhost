import { useRouter } from 'next/router';
import { useCallback, useMemo } from 'react';
import { BILLING_USAGE_SERIES_ACCESSORS } from '@/features/orgs/components/billing/BillingUsage/seriesAccessors';
import type { MetricSeries } from '@/features/orgs/projects/common/metrics/types';
import { getSingleQueryParam } from '@/utils/getSingleQueryParam';

const PROJECTS_KEY = 'usageProjects';

// Keeps the legend's picked project IDs in the URL. Picks are stored rather
// than hidden series because each meter lists different projects, and a
// legend change only edits the projects its meter lists.
export default function useBillingUsageProjectFilter(series: MetricSeries[]) {
  const router = useRouter();
  // Read the key on its own so unrelated URL changes don't churn the
  // selection's identity.
  const projectsParam = getSingleQueryParam(router.query[PROJECTS_KEY]);
  const selectedProjectIDs = useMemo(
    () => new Set(projectsParam?.split(',').filter(Boolean)),
    [projectsParam],
  );

  const hiddenKeys = useMemo(() => {
    if (selectedProjectIDs.size === 0) {
      return [];
    }
    return series
      .filter((item) => !selectedProjectIDs.has(item.labels.projectID))
      .map((item) => BILLING_USAGE_SERIES_ACCESSORS.keyFor(item.labels));
  }, [selectedProjectIDs, series]);

  const setHiddenKeys = useCallback(
    (nextHiddenKeys: string[]) => {
      const hidden = new Set(nextHiddenKeys);
      const query = { ...router.query };
      delete query[PROJECTS_KEY];
      if (hidden.size > 0) {
        const listedProjectIDs = new Set(
          series.map((item) => item.labels.projectID),
        );
        const pickedHere = series
          .filter(
            (item) =>
              !hidden.has(BILLING_USAGE_SERIES_ACCESSORS.keyFor(item.labels)),
          )
          .map((item) => item.labels.projectID);
        const pickedElsewhere = [...selectedProjectIDs].filter(
          (projectID) => !listedProjectIDs.has(projectID),
        );
        query[PROJECTS_KEY] = [...pickedHere, ...pickedElsewhere].join(',');
      }
      router.replace({ pathname: router.pathname, query }, undefined, {
        shallow: true,
        scroll: false,
      });
    },
    [router, selectedProjectIDs, series],
  );

  return { hiddenKeys, setHiddenKeys };
}
