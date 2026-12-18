import {
  StandaloneLayout,
  type StandaloneLayoutProps,
} from '@/components/layout/StandaloneLayout';

export type AccountSettingsLayoutProps = StandaloneLayoutProps;

export default function AccountSettingsLayout({
  children,
  ...props
}: AccountSettingsLayoutProps) {
  return (
    <StandaloneLayout {...props}>
      <div className="flex min-h-0 flex-1 flex-col">{children}</div>
    </StandaloneLayout>
  );
}
