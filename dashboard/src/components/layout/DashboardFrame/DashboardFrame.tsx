import { useCurrentRoute } from '@/components/layout/DashboardNavigation/useCurrentRoute';
import { Header, type HeaderProps } from '@/components/layout/Header';
import { AskAI } from '@/features/ask-ai/components/AskAI';

interface DashboardFrameProps extends HeaderProps {
  hasNavigation?: boolean;
}

export default function DashboardFrame({
  hasNavigation,
  children,
  ...props
}: DashboardFrameProps) {
  const { orgSlug, appSubdomain } = useCurrentRoute();

  return (
    <AskAI
      orgSlug={orgSlug}
      appSubdomain={appSubdomain}
      hasNavigation={hasNavigation}
      header={<Header {...props} />}
    >
      {children}
    </AskAI>
  );
}
