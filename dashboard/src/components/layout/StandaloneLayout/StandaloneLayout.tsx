import { useRouter } from 'next/router';
import {
  BaseLayout,
  type BaseLayoutProps,
} from '@/components/layout/BaseLayout';
import { DashboardFrame } from '@/components/layout/DashboardFrame';
import { RetryableErrorBoundary } from '@/components/presentational/RetryableErrorBoundary';

export type StandaloneLayoutProps = Omit<BaseLayoutProps, 'className'> & {
  hideHeaderNavigation?: boolean;
};

/**
 * Header across the top, the page below. For pages outside an organization —
 * onboarding, support, account — where the app sidebar has nothing to show.
 */
export default function StandaloneLayout({
  children,
  hideHeaderNavigation = false,
  ...props
}: StandaloneLayoutProps) {
  const router = useRouter();

  return (
    <BaseLayout className="flex h-full flex-col" {...props}>
      <DashboardFrame
        className="shrink-0 py-1"
        hideNavigation={hideHeaderNavigation}
      >
        <main className="relative isolate flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto bg-background">
          <RetryableErrorBoundary
            errorMessageProps={{ className: 'flex flex-col items-center' }}
            resetKeys={[router.asPath]}
          >
            {children}
          </RetryableErrorBoundary>
        </main>
      </DashboardFrame>
    </BaseLayout>
  );
}
