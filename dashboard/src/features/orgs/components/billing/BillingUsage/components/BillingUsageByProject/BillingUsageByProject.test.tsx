import type { ParsedUrlQuery } from 'node:querystring';
import { cloneElement, type ReactElement } from 'react';
import type { BillingUsageReport } from '@/features/orgs/components/billing/BillingUsage/types';
import { render, screen, TestUserEvent, within } from '@/tests/testUtils';
import BillingUsageByProject from './BillingUsageByProject';

const url = vi.hoisted(() => {
  let query: ParsedUrlQuery = {};
  const listeners = new Set<VoidFunction>();
  return {
    getQuery: () => query,
    setQuery: (next: ParsedUrlQuery) => {
      query = next;
      listeners.forEach((listener) => {
        listener();
      });
    },
    subscribe: (listener: VoidFunction) => {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
  };
});

vi.mock('next/router', async () => {
  const { useSyncExternalStore } = await import('react');
  return {
    useRouter: () => ({
      pathname: '/orgs/[orgSlug]/billing/usage',
      query: useSyncExternalStore(url.subscribe, url.getQuery),
      replace: ({ query }: { query: ParsedUrlQuery }) => url.setQuery(query),
    }),
  };
});

function setUrlQuery(query: ParsedUrlQuery) {
  url.setQuery(query);
}

// jsdom has no layout, so the chart gets a fixed size to render its legend.
vi.mock('recharts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('recharts')>()),
  ResponsiveContainer: ({ children }: { children: ReactElement }) =>
    cloneElement(children, { width: 800, height: 300 } as never),
}));

// Fixed dates in the middle of a billing cycle, so the reports are in the
// current cycle in the tests' time zone, Europe/Helsinki, whenever the tests
// run.
const REPORT_END = '2026-10-15T12:00:00.000Z';

function report(
  projectID: string,
  projectName: string,
  type: BillingUsageReport['type'],
): BillingUsageReport {
  return {
    projectID,
    projectName,
    isDeleted: false,
    type,
    value: 10,
    reportEnds: REPORT_END,
  };
}

const currentCycle = {
  start: '2026-10-01T00:00:00.000Z',
  end: '2026-11-01T00:00:00.000Z',
};

const usageReports = [
  report('alpha-id', 'Alpha', 'egress'),
  report('beta-id', 'Beta', 'egress'),
  report('alpha-id', 'Alpha', 'functions'),
  report('beta-id', 'Beta', 'functions'),
];

function renderUsage(reports = usageReports) {
  return render(
    <BillingUsageByProject
      usageReports={reports}
      currentCycle={currentCycle}
      refreshing={false}
      onRefresh={vi.fn()}
      showIncludedUsage
    />,
  );
}

describe('BillingUsageByProject', () => {
  beforeEach(() => {
    window.localStorage.clear();
    setUrlQuery({});
  });

  it('marks the previous billing cycle as partial when its first days are no longer available', () => {
    // The reports go back to Jul 3 in the tests' time zone, Europe/Helsinki,
    // and the previous cycle started on Jul 1.
    setUrlQuery({ usageRange: 'previousBillingCycle' });

    render(
      <BillingUsageByProject
        usageReports={[
          {
            ...report('alpha-id', 'Alpha', 'egress'),
            reportEnds: '2026-07-03T08:00:00.000Z',
          },
          {
            ...report('alpha-id', 'Alpha', 'egress'),
            reportEnds: '2026-08-31T08:00:00.000Z',
          },
        ]}
        currentCycle={{
          start: '2026-08-01T00:00:00.000Z',
          end: '2026-09-01T00:00:00.000Z',
        }}
        refreshing={false}
        onRefresh={vi.fn()}
        showIncludedUsage
      />,
    );

    expect(
      screen.getByRole('button', {
        name: 'Previous billing cycle · Jul 3 – Aug 1 (partial)',
      }),
    ).toBeInTheDocument();
  });

  it('includes the usage reported between a late renewal and midnight in the current billing cycle', () => {
    // The cycle starts on Dec 1 at 5 PM in Europe/Helsinki. Alpha's report is
    // from before it, and Beta's from 10 PM.
    render(
      <BillingUsageByProject
        usageReports={[
          {
            ...report('alpha-id', 'Alpha', 'egress'),
            reportEnds: '2026-12-01T12:00:00.000Z',
          },
          {
            ...report('beta-id', 'Beta', 'egress'),
            reportEnds: '2026-12-01T20:00:00.000Z',
          },
        ]}
        currentCycle={{
          start: '2026-12-01T15:00:00.000Z',
          end: '2027-01-01T15:00:00.000Z',
        }}
        refreshing={false}
        onRefresh={vi.fn()}
        showIncludedUsage
      />,
    );

    expect(screen.getByRole('button', { name: 'Beta' })).toBeInTheDocument();
    expect(
      within(
        screen.getByRole('region', { name: 'Selected usage summary' }),
      ).getByText('10 MB'),
    ).toBeInTheDocument();
  });

  it('keeps the chart view chosen in this browser', async () => {
    const user = new TestUserEvent();
    const { unmount } = renderUsage();

    expect(
      screen.getByText(
        'Usage by project, added up from the start of each billing cycle.',
      ),
    ).toBeInTheDocument();

    await user.click(screen.getByRole('tab', { name: 'Daily' }));

    expect(
      screen.getByText('Usage by project for each day.'),
    ).toBeInTheDocument();

    unmount();
    renderUsage();

    expect(screen.getByRole('tab', { name: 'Daily' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    expect(
      screen.getByText('Usage by project for each day.'),
    ).toBeInTheDocument();
  });

  it('shows only the projects selected in the URL', () => {
    setUrlQuery({ usageProjects: 'alpha-id' });
    renderUsage();

    expect(screen.getByRole('button', { name: 'Alpha' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    expect(screen.getByRole('button', { name: 'Beta' })).toHaveAttribute(
      'aria-pressed',
      'false',
    );
  });

  it('puts the project picked in the legend in the URL, next to the time range', async () => {
    const user = new TestUserEvent();
    setUrlQuery({ usageRange: '30d' });
    renderUsage();

    await user.click(screen.getByRole('button', { name: 'Alpha' }));

    expect(url.getQuery()).toEqual({
      usageRange: '30d',
      usageProjects: 'alpha-id',
    });
    expect(screen.getByRole('button', { name: 'Beta' })).toHaveAttribute(
      'aria-pressed',
      'false',
    );
  });

  it('removes the projects from the URL when every project is shown again', async () => {
    const user = new TestUserEvent();
    setUrlQuery({ usageRange: '30d', usageProjects: 'alpha-id' });
    renderUsage();

    await user.click(screen.getByRole('button', { name: 'Alpha' }));

    expect(url.getQuery()).toEqual({ usageRange: '30d' });
    expect(screen.getByRole('button', { name: 'Beta' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
  });

  it('keeps the selected project after switching meters, hiding projects that only report the new meter', async () => {
    const user = new TestUserEvent();
    renderUsage([...usageReports, report('gamma-id', 'Gamma', 'functions')]);

    await user.click(screen.getByRole('button', { name: 'Alpha' }));
    await user.click(screen.getByRole('tab', { name: 'Function duration' }));

    expect(screen.getByRole('button', { name: 'Alpha' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    expect(screen.getByRole('button', { name: 'Beta' })).toHaveAttribute(
      'aria-pressed',
      'false',
    );
    expect(screen.getByRole('button', { name: 'Gamma' })).toHaveAttribute(
      'aria-pressed',
      'false',
    );
  });

  it('keeps projects picked on other meters when adding a project with Shift-click', async () => {
    const user = new TestUserEvent();
    setUrlQuery({ usageProjects: 'alpha-id,beta-id' });
    renderUsage([
      ...usageReports,
      report('beta-id', 'Beta', 'dedicatedCompute'),
      report('delta-id', 'Delta', 'dedicatedCompute'),
      report('gamma-id', 'Gamma', 'dedicatedCompute'),
    ]);

    await user.click(screen.getByRole('tab', { name: 'Compute' }));
    await user.keyboard('{Shift>}');
    await user.click(screen.getByRole('button', { name: 'Delta' }));
    await user.keyboard('{/Shift}');

    expect(url.getQuery()).toEqual({
      usageProjects: 'beta-id,delta-id,alpha-id',
    });
  });

  it('keeps the selected project after switching between month to date and daily values', async () => {
    const user = new TestUserEvent();
    renderUsage();

    await user.click(screen.getByRole('button', { name: 'Alpha' }));
    await user.click(screen.getByRole('tab', { name: 'Daily' }));

    expect(screen.getByRole('button', { name: 'Beta' })).toHaveAttribute(
      'aria-pressed',
      'false',
    );
  });

  it('shows every project on a meter the selected project did not report, and selects it again on the meters it did', async () => {
    const user = new TestUserEvent();
    renderUsage([
      ...usageReports,
      report('beta-id', 'Beta', 'dedicatedCompute'),
    ]);

    await user.click(screen.getByRole('button', { name: 'Alpha' }));
    await user.click(screen.getByRole('tab', { name: 'Compute' }));

    expect(screen.getByRole('button', { name: 'Beta' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );

    await user.click(screen.getByRole('tab', { name: 'Egress' }));

    expect(screen.getByRole('button', { name: 'Beta' })).toHaveAttribute(
      'aria-pressed',
      'false',
    );
  });

  it('keeps the projects picked on other meters when clicking the only project a meter lists', async () => {
    const user = new TestUserEvent();
    setUrlQuery({ usageProjects: 'alpha-id' });
    renderUsage([
      ...usageReports,
      report('beta-id', 'Beta', 'dedicatedCompute'),
    ]);

    await user.click(screen.getByRole('tab', { name: 'Compute' }));
    await user.click(screen.getByRole('button', { name: 'Beta' }));
    await user.click(screen.getByRole('tab', { name: 'Egress' }));

    expect(screen.getByRole('button', { name: 'Alpha' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    expect(screen.getByRole('button', { name: 'Beta' })).toHaveAttribute(
      'aria-pressed',
      'false',
    );
  });

  it('shows every project again when the only visible one leaves the chart', async () => {
    const user = new TestUserEvent();
    const { rerender } = render(
      <BillingUsageByProject
        usageReports={usageReports}
        currentCycle={currentCycle}
        refreshing={false}
        onRefresh={vi.fn()}
        showIncludedUsage
      />,
    );

    await user.click(screen.getByRole('button', { name: 'Beta' }));
    rerender(
      <BillingUsageByProject
        usageReports={usageReports.filter(
          (usageReport) => usageReport.projectID !== 'beta-id',
        )}
        currentCycle={currentCycle}
        refreshing={false}
        onRefresh={vi.fn()}
        showIncludedUsage
      />,
    );

    expect(screen.getByRole('button', { name: 'Alpha' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
  });

  it('leaves out deleted projects with no usage in the selected range', () => {
    const lastMonth = '2026-09-10T00:00:00.000Z';
    const deletedReports = Array.from({ length: 6 }, (_, index) => ({
      projectID: `gone-${index}`,
      projectName: `gone-${index}`,
      isDeleted: true,
      type: 'egress' as const,
      value: 5,
      reportEnds: lastMonth,
    }));

    render(
      <BillingUsageByProject
        usageReports={[...usageReports, ...deletedReports]}
        currentCycle={currentCycle}
        refreshing={false}
        onRefresh={vi.fn()}
        showIncludedUsage
      />,
    );

    expect(screen.getByRole('button', { name: 'Alpha' })).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /Deleted/ }),
    ).not.toBeInTheDocument();
  });
});
