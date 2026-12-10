// biome-ignore lint/style/noExcessiveLinesPerFile: existing violation; split this file when you change it. Never add new suppressions for this rule.
import { SiDiscord, SiGithub } from '@icons-pack/react-simple-icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  BookOpenIcon,
  ExternalLinkIcon,
  LifeBuoyIcon,
  ListFilter,
  MessageSquare,
  PlusIcon,
} from 'lucide-react';
import Link from 'next/link';
import { useRouter } from 'next/router';
import { useEffect, useRef, useState } from 'react';
import { Avatar } from '@/components/ui/v3/avatar';
import { Badge } from '@/components/ui/v3/badge';
import { Button } from '@/components/ui/v3/button';
import { Checkbox } from '@/components/ui/v3/checkbox';
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from '@/components/ui/v3/dropdown-menu';
import {
  type InputSuggestion,
  InputWithSuggestions,
} from '@/components/ui/v3/input-with-suggestions';
import { Label } from '@/components/ui/v3/label';
import { Spinner } from '@/components/ui/v3/spinner';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/v3/table';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/v3/tabs';
import {
  SupportBreadcrumb,
  SupportError,
} from '@/features/support/components/SupportArea';
import {
  TicketSeverity,
  TicketStatus,
} from '@/features/support/components/TicketBadges';
import { useSupportSession } from '@/features/support/hooks/useSupportSession';
import { useSupportSubscription } from '@/features/support/hooks/useSupportSubscription';
import {
  attentionStatuses,
  PAGE_SIZE,
  STATUSES,
  supportInitials,
  type TicketSearch,
  ticketFilter,
  ticketSearchSchema,
} from '@/features/support/utils/tickets';
import {
  DashboardSupportQueueChangesDocument,
  type DashboardSupportQueueChangesSubscription,
  DashboardSupportTicketsDocument,
  type DashboardSupportTicketsQuery,
} from '@/generated/graphql';
import { cn } from '@/lib/utils';

const SUGGESTION_LIMIT = 8;
const PLACE_SUGGESTION_LIMIT = 3;

function ticketSuggestions(
  rows: DashboardSupportTicketsQuery['supportTickets'],
  query: string,
): InputSuggestion[] {
  const tickets = rows.map((ticket) => ({
    label: ticket.title,
    value: `#${ticket.number}`,
  }));
  // Rows also match on their title or number, so only offer the organization
  // and project names that contain the query, and leave room for tickets.
  const normalizedQuery = query.toLowerCase();
  const places = [
    ...new Set(
      rows.flatMap((ticket) =>
        ticket.projectName
          ? [ticket.organizationName, ticket.projectName]
          : [ticket.organizationName],
      ),
    ),
  ]
    .filter((name) => name.toLowerCase().includes(normalizedQuery))
    .slice(0, PLACE_SUGGESTION_LIMIT)
    .map((name) => ({ label: name, value: name }));
  return [...places, ...tickets].slice(0, SUGGESTION_LIMIT);
}

// biome-ignore lint/complexity/noExcessiveCognitiveComplexity: existing violation; split this function when you change it. Never add new suppressions for this rule.
// biome-ignore lint/complexity/noExcessiveLinesPerFunction: existing violation; split this function when you change it. Never add new suppressions for this rule.
export default function TicketList() {
  const router = useRouter();
  const { user, isAgent, queryKey, request } = useSupportSession();
  const pageSize = PAGE_SIZE;
  const defaultStatus: TicketSearch['status'] = isAgent
    ? 'attention'
    : 'active';
  const parsedSearch = ticketSearchSchema.parse(router.query);
  const urlSearch =
    router.query.status === undefined
      ? { ...parsedSearch, status: defaultStatus }
      : parsedSearch;
  const queueAvailability = useQuery({
    queryKey: [...queryKey, 'customer-queue-availability'],
    queryFn: async ({ signal }) => {
      const [open, closed] = await Promise.all(
        (['active', 'finished'] as const).map((status) =>
          request<DashboardSupportTicketsQuery>(
            DashboardSupportTicketsDocument,
            {
              where: ticketFilter(
                { status, q: '', organization: '', queue: 'all', page: 0 },
                '',
                false,
              ),
              offset: 0,
            },
            signal,
          ),
        ),
      );
      return open.supportTickets.length > 0 && closed.supportTickets.length > 0;
    },
    enabled: !isAgent && !!user && router.isReady,
    cacheTime: 0,
    retry: false,
  });
  const waitingForQueues =
    !isAgent && !!user && router.isReady && queueAvailability.isLoading;
  const showQueueTabs =
    isAgent || (queueAvailability.isSuccess && queueAvailability.data);
  const search = !showQueueTabs
    ? { ...urlSearch, status: 'all' as const }
    : urlSearch.status === 'attention' && !isAgent
      ? { ...urlSearch, status: 'active' as const }
      : urlSearch;
  const needsAttention = attentionStatuses(isAgent);
  const [query, setQuery] = useState(search.q);
  const [suggestionQuery, setSuggestionQuery] = useState('');
  useEffect(() => {
    setQuery(search.q);
  }, [search.q]);
  useEffect(() => {
    const timeout = setTimeout(() => setSuggestionQuery(query.trim()), 200);
    return () => clearTimeout(timeout);
  }, [query]);
  const suggestionWhere = ticketFilter(
    { ...search, q: suggestionQuery, statusFilters: '', page: 0 },
    user?.id ?? '',
    isAgent,
  );
  const suggestions = useQuery({
    queryKey: [...queryKey, 'ticket-suggestions', suggestionWhere],
    queryFn: ({ signal }) =>
      request<DashboardSupportTicketsQuery>(
        DashboardSupportTicketsDocument,
        { where: suggestionWhere, offset: 0 },
        signal,
      ),
    enabled:
      !!user &&
      router.isReady &&
      !waitingForQueues &&
      suggestionQuery.length >= 2,
    cacheTime: 0,
    retry: false,
    keepPreviousData: true,
  });
  const suggestionRows =
    suggestionQuery.length >= 2 && !suggestions.isError
      ? (suggestions.data?.supportTickets ?? [])
      : [];
  const tickets = useQuery({
    queryKey: [...queryKey, 'tickets', search],
    queryFn: ({ signal }) =>
      request<DashboardSupportTicketsQuery>(
        DashboardSupportTicketsDocument,
        {
          where: ticketFilter(search, user?.id ?? '', isAgent),
          offset: search.page * pageSize,
        },
        signal,
      ),
    enabled: !!user && router.isReady && !waitingForQueues,
    cacheTime: 0,
    retry: 1,
    retryDelay: 500,
  });
  const client = useQueryClient();
  const queueWhere = ticketFilter(search, user?.id ?? '', isAgent);
  const queueSignal = useRef<{ where: string; aggregate: string }>(undefined);
  function refreshQueue() {
    void client.invalidateQueries({ queryKey: [...queryKey, 'tickets'] });
    void client.invalidateQueries({
      queryKey: [...queryKey, 'customer-queue-availability'],
    });
  }
  useSupportSubscription<DashboardSupportQueueChangesSubscription>({
    document: DashboardSupportQueueChangesDocument,
    variables: { where: queueWhere },
    enabled: !!user && router.isReady && !waitingForQueues,
    onData: ({ supportTicketsAggregate }) => {
      // The first value for a filter is the baseline; later ones mean a ticket
      // was added, updated, or left the filter.
      const previous = queueSignal.current;
      const where = JSON.stringify(queueWhere);
      const aggregate = JSON.stringify(supportTicketsAggregate.aggregate);
      queueSignal.current = { where, aggregate };
      if (previous?.where === where && previous.aggregate !== aggregate) {
        refreshQueue();
      }
    },
    onReconnect: refreshQueue,
  });
  const loadingTickets =
    !user ||
    !router.isReady ||
    waitingForQueues ||
    (!tickets.isSuccess && !tickets.isError);
  const rows = tickets.data?.supportTickets ?? [];
  const emptyQueue =
    tickets.isSuccess &&
    !loadingTickets &&
    rows.length === 0 &&
    search.page === 0 &&
    !search.q &&
    !search.organization &&
    (search.status === 'active' ||
      search.status === 'attention' ||
      !showQueueTabs) &&
    !search.statusFilters &&
    search.queue === 'all';
  function changeSearch(changes: Partial<TicketSearch>) {
    void router.replace(
      {
        pathname: router.pathname,
        query: { ...urlSearch, page: 0, ...changes },
      },
      undefined,
      { shallow: true },
    );
  }

  return (
    <div className="flex grow flex-col gap-6 p-5 sm:p-8">
      <SupportBreadcrumb currentPage="All tickets" isTicketList />
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex items-center gap-2">
          <h1 className="font-semibold text-2xl">Tickets</h1>
          {isAgent && <Badge variant="outline">Agent</Badge>}
        </div>
        {(isAgent || (!loadingTickets && !emptyQueue)) && (
          <Button asChild>
            <Link href="/support/ticket">
              <PlusIcon className="mr-2 size-4" />
              Create ticket
            </Link>
          </Button>
        )}
      </header>
      <div className="flex flex-wrap items-center justify-between gap-3">
        {showQueueTabs && (
          <Tabs
            value={
              search.status === 'finished' ||
              search.status === 'active' ||
              search.status === 'attention'
                ? search.status
                : 'all'
            }
            onValueChange={(status) =>
              changeSearch({
                status: ticketSearchSchema.shape.status.parse(status),
                statusFilters: '',
              })
            }
          >
            <TabsList variant="underline" aria-label="Ticket queues">
              <TabsTrigger variant="underline" value="active">
                Open
              </TabsTrigger>
              {isAgent && (
                <TabsTrigger variant="underline" value="attention">
                  Needs attention
                </TabsTrigger>
              )}
              <TabsTrigger variant="underline" value="finished">
                Closed
              </TabsTrigger>
              <TabsTrigger variant="underline" value="all">
                All
              </TabsTrigger>
            </TabsList>
          </Tabs>
        )}
        <div className="flex w-full min-w-0 flex-wrap items-center gap-2 sm:ml-auto sm:w-auto">
          {isAgent && (
            <div className="mr-2 flex items-center gap-2">
              <Checkbox
                id="support-assigned-to-me"
                checked={search.queue === 'mine'}
                onCheckedChange={(checked) =>
                  changeSearch({ queue: checked === true ? 'mine' : 'all' })
                }
              />
              <Label
                htmlFor="support-assigned-to-me"
                className="cursor-pointer whitespace-nowrap font-normal text-sm"
              >
                Assigned to me
              </Label>
            </div>
          )}
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="outline">
                <ListFilter aria-hidden="true" className="mr-2 size-4" /> Status
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              {STATUSES.filter((status) => {
                if (search.status === 'attention') {
                  return needsAttention.includes(status);
                }
                const finished = status === 'closed' || status === 'resolved';
                return search.status === 'finished'
                  ? finished
                  : search.status !== 'active' || !finished;
              }).map((status) => {
                const selected = (search.statusFilters ?? '')
                  .split(',')
                  .filter(Boolean);
                return (
                  <DropdownMenuCheckboxItem
                    key={status}
                    checked={selected.includes(status)}
                    onSelect={(event) => event.preventDefault()}
                    onCheckedChange={(checked) =>
                      changeSearch({
                        statusFilters: (checked
                          ? [...selected, status]
                          : selected.filter((value) => value !== status)
                        ).join(','),
                      })
                    }
                  >
                    <TicketStatus status={status} isAgent={isAgent} />
                  </DropdownMenuCheckboxItem>
                );
              })}
            </DropdownMenuContent>
          </DropdownMenu>
          <form
            className="w-full min-w-0 sm:w-auto"
            onSubmit={(event) => {
              event.preventDefault();
              changeSearch({ q: query, organization: '' });
            }}
          >
            <InputWithSuggestions
              aria-label="Search tickets"
              placeholder="Search tickets, projects or #id"
              value={query}
              maxLength={200}
              onChange={setQuery}
              suggestions={ticketSuggestions(suggestionRows, suggestionQuery)}
              filterSuggestions={false}
              onSuggestionSelect={(value) => {
                const ticket = suggestionRows.find(
                  (row) => `#${row.number}` === value,
                );
                if (ticket) {
                  void router.push(`/support/tickets/${ticket.id}`);
                  return;
                }
                changeSearch({ q: value, organization: '' });
              }}
              containerClassName="sm:w-72"
            />
          </form>
        </div>
      </div>
      {tickets.isError ? (
        <SupportError
          message="Unable to load support tickets. Please try again."
          retry={() => {
            void tickets.refetch();
          }}
        />
      ) : loadingTickets ? (
        <div className="flex min-h-28 items-center justify-center">
          <Spinner>Loading tickets…</Spinner>
        </div>
      ) : rows.length === 0 ? (
        <div className="flex min-h-80 w-full flex-col items-center justify-center rounded-lg border px-6 py-20 text-center sm:min-h-112 sm:px-8 sm:py-32">
          <div className="rounded-full bg-muted p-3">
            <LifeBuoyIcon
              aria-hidden="true"
              className="size-6 text-muted-foreground"
            />
          </div>
          <h2 className="mt-4 font-semibold">
            {!emptyQueue
              ? 'No tickets match'
              : !isAgent
                ? 'No tickets yet'
                : search.status === 'attention'
                  ? 'Nothing needs attention'
                  : 'No tickets in this queue'}
          </h2>
          {emptyQueue ? (
            !isAgent && (
              <>
                <p className="mt-1 max-w-sm text-muted-foreground text-sm">
                  Need help? Create a ticket and we'll reply here.
                </p>
                <Button asChild className="mt-6">
                  <Link href="/support/ticket">
                    <PlusIcon className="mr-2 size-4" />
                    Create ticket
                  </Link>
                </Button>
              </>
            )
          ) : (
            <Button
              variant="ghost"
              className="mt-6"
              onClick={() =>
                changeSearch({
                  q: '',
                  organization: '',
                  status: defaultStatus,
                  statusFilters: '',
                  queue: 'all',
                })
              }
            >
              Clear filters
            </Button>
          )}
        </div>
      ) : (
        <Table className="table-fixed md:table-auto">
          <TableHeader>
            <TableRow className="hover:bg-transparent">
              <TableHead className="pr-2 pl-5 text-foreground">
                Ticket
              </TableHead>
              <TableHead className="hidden text-foreground md:table-cell">
                Status
              </TableHead>
              <TableHead className="hidden text-foreground md:table-cell">
                Severity
              </TableHead>
              {isAgent && (
                <TableHead className="hidden text-foreground md:table-cell">
                  Assignee
                </TableHead>
              )}
              <TableHead className="hidden text-right text-foreground md:table-cell">
                Updated
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {/** biome-ignore lint/complexity/noExcessiveCognitiveComplexity: existing violation; split this function when you change it. Never add new suppressions for this rule. */}
            {rows.slice(0, pageSize).map((ticket) => {
              const replies = ticket.comments_aggregate?.aggregate?.count ?? 0;
              const attention = needsAttention.includes(ticket.status);
              const updated = new Intl.DateTimeFormat(undefined, {
                month: 'short',
                day: 'numeric',
                hour: '2-digit',
                minute: '2-digit',
              }).format(new Date(ticket.updatedAt));
              return (
                <TableRow
                  key={ticket.id}
                  className="group relative cursor-pointer hover:bg-muted/20"
                >
                  <TableCell className="max-w-md py-3 pr-2 pl-5">
                    {attention && (
                      <span
                        aria-hidden="true"
                        className="mr-1.5 -ml-3.5 inline-block size-2 rounded-full bg-primary align-middle"
                      />
                    )}
                    <Link
                      href={`/support/tickets/${ticket.id}`}
                      className={cn(
                        'break-words after:absolute after:inset-0 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring group-hover:text-primary',
                        attention ? 'font-semibold' : 'font-medium',
                      )}
                    >
                      {ticket.title}
                    </Link>
                    {attention && (
                      <span className="sr-only"> Needs attention</span>
                    )}
                    <p className="mt-1 flex flex-wrap items-center gap-x-2 text-muted-foreground text-xs">
                      <span className="font-mono">#{ticket.number}</span>
                      <span>
                        · {ticket.requesterName} – {ticket.organizationName}
                      </span>
                      {replies > 0 && (
                        <span className="inline-flex items-center gap-1">
                          ·{' '}
                          <MessageSquare
                            aria-hidden="true"
                            className="size-3"
                          />
                          {replies}
                          <span className="sr-only">
                            {replies === 1 ? ' reply' : ' replies'}
                          </span>
                        </span>
                      )}
                    </p>
                    <div className="mt-2 space-y-1 md:hidden">
                      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                        <TicketStatus
                          status={ticket.status}
                          isAgent={isAgent}
                        />
                        <TicketSeverity severity={ticket.severity} />
                      </div>
                      <div className="flex flex-wrap gap-x-3 gap-y-1 break-words text-muted-foreground text-xs">
                        {isAgent && (
                          <span>{ticket.assigneeName ?? 'Unassigned'}</span>
                        )}
                        <time dateTime={ticket.updatedAt}>{updated}</time>
                      </div>
                    </div>
                  </TableCell>
                  <TableCell className="hidden py-3 md:table-cell">
                    <TicketStatus status={ticket.status} isAgent={isAgent} />
                  </TableCell>
                  <TableCell className="hidden py-3 md:table-cell">
                    <TicketSeverity severity={ticket.severity} />
                  </TableCell>
                  {isAgent && (
                    <TableCell className="hidden py-3 md:table-cell">
                      {ticket.assigneeName ? (
                        <span className="inline-flex items-center gap-2 whitespace-nowrap text-sm">
                          <Avatar
                            className="h-6 w-6 text-[0.625rem]"
                            name={ticket.assigneeName}
                            colorFromName
                            fallback={supportInitials(ticket.assigneeName)}
                          />
                          {ticket.assigneeName}
                        </span>
                      ) : (
                        <span className="text-muted-foreground text-sm">
                          Unassigned
                        </span>
                      )}
                    </TableCell>
                  )}
                  <TableCell className="hidden whitespace-nowrap py-3 text-right text-muted-foreground text-xs md:table-cell">
                    <time dateTime={ticket.updatedAt}>{updated}</time>
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      )}
      {!loadingTickets && (search.page > 0 || rows.length > pageSize) && (
        <div className="flex justify-end gap-2">
          <Button
            variant="outline"
            size="sm"
            disabled={search.page === 0 || tickets.isFetching}
            onClick={() => changeSearch({ page: search.page - 1 })}
          >
            Previous
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={
              tickets.isError || rows.length <= pageSize || tickets.isFetching
            }
            onClick={() => changeSearch({ page: search.page + 1 })}
          >
            Next
          </Button>
        </div>
      )}
      <section
        className="mt-auto pt-6"
        aria-labelledby="support-help-heading"
        hidden={loadingTickets}
      >
        <h2
          id="support-help-heading"
          className="mb-3 font-medium text-muted-foreground text-sm"
        >
          Other ways to get help
        </h2>
        <div className="grid gap-4 sm:grid-cols-3">
          <Link
            href="https://docs.nhost.io"
            target="_blank"
            rel="noopener noreferrer"
            className="group flex flex-col gap-1 rounded-lg border bg-muted/10 p-4 transition-colors hover:border-primary/50 hover:bg-muted/20 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <span className="flex items-center justify-between">
              <BookOpenIcon
                aria-hidden="true"
                className="size-5 text-muted-foreground"
              />
              <ExternalLinkIcon
                aria-hidden="true"
                className="size-4 text-muted-foreground transition-colors group-hover:text-foreground"
              />
            </span>
            <span className="mt-3 font-semibold text-sm">Read the docs</span>{' '}
            <span className="text-muted-foreground text-sm">
              Guides and answers for every Nhost feature.
            </span>{' '}
            <span className="sr-only">(opens in a new tab)</span>
          </Link>
          <Link
            href="https://github.com/nhost/nhost/issues/new/choose"
            target="_blank"
            rel="noopener noreferrer"
            className="group flex flex-col gap-1 rounded-lg border bg-muted/10 p-4 transition-colors hover:border-primary/50 hover:bg-muted/20 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <span className="flex items-center justify-between">
              <SiGithub
                aria-hidden="true"
                className="size-5 text-muted-foreground"
              />
              <ExternalLinkIcon
                aria-hidden="true"
                className="size-4 text-muted-foreground transition-colors group-hover:text-foreground"
              />
            </span>
            <span className="mt-3 font-semibold text-sm">Report on GitHub</span>{' '}
            <span className="text-muted-foreground text-sm">
              Found a bug or want a feature? Open an issue.
            </span>{' '}
            <span className="sr-only">(opens in a new tab)</span>
          </Link>
          <Link
            href="https://discord.com/invite/9V7Qb2U"
            target="_blank"
            rel="noopener noreferrer"
            className="group flex flex-col gap-1 rounded-lg border bg-muted/10 p-4 transition-colors hover:border-primary/50 hover:bg-muted/20 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <span className="flex items-center justify-between">
              <SiDiscord
                aria-hidden="true"
                className="size-5 text-muted-foreground"
              />
              <ExternalLinkIcon
                aria-hidden="true"
                className="size-4 text-muted-foreground transition-colors group-hover:text-foreground"
              />
            </span>
            <span className="mt-3 font-semibold text-sm">
              Ask the community
            </span>{' '}
            <span className="text-muted-foreground text-sm">
              Get help from other developers on Discord.
            </span>{' '}
            <span className="sr-only">(opens in a new tab)</span>
          </Link>
        </div>
      </section>
    </div>
  );
}
