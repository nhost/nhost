import { subMinutes } from 'date-fns';
import { useRouter } from 'next/router';
import { useState } from 'react';
import type { LogsFilterFormValues } from '@/features/orgs/projects/logs/components/LogsHeader';
import { CoreLogService } from '@/features/orgs/projects/logs/utils/constants/services';
import { DEFAULT_LOG_INTERVAL } from '@/utils/constants/common';
import { getSingleQueryParam } from '@/utils/getSingleQueryParam';

function initialFilters() {
  const now = new Date();
  return {
    from: subMinutes(now, DEFAULT_LOG_INTERVAL).toISOString(),
    to: now.toISOString(),
    interval: DEFAULT_LOG_INTERVAL,
    regexFilter: '',
  };
}

export default function useLogsFilters() {
  const router = useRouter();
  const service =
    getSingleQueryParam(router.query.service) || CoreLogService.ALL;
  const [filters, setFilters] =
    useState<Omit<LogsFilterFormValues, 'service'>>(initialFilters);

  function onSubmitFilterValues({
    service: selected,
    ...values
  }: LogsFilterFormValues) {
    setFilters(values);
    if (!selected || selected === service) {
      return;
    }
    const query = { ...router.query };
    if (selected === CoreLogService.ALL) {
      delete query.service;
    } else {
      query.service = selected;
    }
    void router.replace({ pathname: router.pathname, query }, undefined, {
      shallow: true,
      scroll: false,
    });
  }

  return {
    filters: {
      ...filters,
      service,
      to: filters.to ?? null,
      regexFilter: filters.regexFilter ?? '',
    },
    onSubmitFilterValues,
  };
}
