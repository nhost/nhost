import { useState } from 'react';
import { PaginationControls } from '@/features/orgs/projects/events/common/components/PaginationControls';
import { useEventPagination } from '@/features/orgs/projects/events/common/hooks/useEventPagination';
import { useGetScheduledEventLogsQuery } from '@/features/orgs/projects/events/common/hooks/useGetScheduledEventLogsQuery';
import type { EventsSection } from '@/features/orgs/projects/events/common/types';
import { CreateOneOffForm } from '@/features/orgs/projects/events/one-offs/components/CreateOneOffForm';
import { OneOffEventsDataTable } from '@/features/orgs/projects/events/one-offs/components/OneOffEventsDataTable';
export default function OneOffsView() {
  const [eventLogsSection, setEventLogsSection] =
    useState<EventsSection>('all');

  const {
    offset,
    limit,
    setLimitAndReset,
    goPrev,
    goNext,
    hasNoPreviousPage,
    hasNoNextPage,
    data: eventsData,
    isLoading: isEventsLoading,
    error: eventsError,
  } = useEventPagination({
    initialLimit: 10,
    useQueryHook: useGetScheduledEventLogsQuery,
    getQueryArgs: (limitArg, offsetArg) => ({
      type: 'one_off' as const,
      eventLogsSection,
      limit: limitArg,
      offset: offsetArg,
    }),
  });

  if (eventsError) {
    throw eventsError;
  }

  return (
    <div className="flex h-full w-full flex-col overflow-hidden bg-background">
      <div className="sticky top-0 z-10 flex flex-wrap items-center gap-3 border-b-1 bg-background p-4">
        <h1>One-Off Scheduled Events</h1>

        <div className="ml-auto flex flex-wrap items-center justify-end gap-3">
          <PaginationControls
            className="w-auto p-0"
            offset={offset}
            limit={limit}
            hasNoPreviousPage={hasNoPreviousPage}
            hasNoNextPage={hasNoNextPage}
            onPrev={goPrev}
            onNext={() => !hasNoNextPage && goNext()}
            onChangeLimit={setLimitAndReset}
          />
          <CreateOneOffForm />
        </div>
      </div>
      <OneOffEventsDataTable
        eventLogsSection={eventLogsSection}
        onEventLogsSectionChange={setEventLogsSection}
        data={eventsData}
        isLoading={isEventsLoading}
        limit={limit}
      />
    </div>
  );
}
