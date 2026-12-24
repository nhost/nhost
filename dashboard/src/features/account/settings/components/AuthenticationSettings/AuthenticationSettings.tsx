import { useRouter } from 'next/router';
import { type ComponentType, useEffect } from 'react';
import { RetryableErrorBoundary } from '@/components/presentational/RetryableErrorBoundary';
import type { AuthenticationSection } from '@/constants/accountSettingsTabs';
import { AccountMfaSettings } from '@/features/account/settings/components/AccountMfaSettings';
import { PasswordSettings } from '@/features/account/settings/components/PasswordSettings';
import { SecurityKeysSettings } from '@/features/account/settings/components/SecurityKeysSettings';
import { SocialProvidersSettings } from '@/features/account/settings/components/SocialProvidersSettings';
import highlightSection from '@/features/account/settings/utils/highlightSection';
import { cn } from '@/lib/utils';

interface Section {
  id: AuthenticationSection;
  /** Names the section for screen readers. The card shows it visually. */
  title: string;
  Card: ComponentType;
}

const ROWS: Section[][] = [
  [{ id: 'password', title: 'Password', Card: PasswordSettings }],
  [
    {
      id: 'multi-factor-authentication',
      title: 'Multi-factor authentication',
      Card: AccountMfaSettings,
    },
    {
      id: 'connected-accounts',
      title: 'Connected accounts',
      Card: SocialProvidersSettings,
    },
  ],
  [{ id: 'passkeys', title: 'Passkeys', Card: SecurityKeysSettings }],
];

function AuthenticationSectionBlock({ id, title, Card }: Section) {
  return (
    // The card is the only child. `highlightSection` sets data-highlighted
    // for a moment, giving it a ring and a soft blue tint that fade out.
    <section
      id={id}
      aria-label={title}
      className="grid scroll-mt-6 [&>:last-child]:transition-[box-shadow,background-color] [&>:last-child]:duration-700 motion-reduce:[&>:last-child]:transition-none [&[data-highlighted=true]>:last-child]:bg-primary/5 [&[data-highlighted=true]>:last-child]:shadow-[0_0_0_2px_hsl(var(--primary)/0.6)]"
    >
      <RetryableErrorBoundary>
        <Card />
      </RetryableErrorBoundary>
    </section>
  );
}

export default function AuthenticationSettings() {
  const { asPath } = useRouter();
  const hash = asPath.split('#')[1];

  // The page scrolls inside its own container and the cards render after
  // the tab switch, so go to the linked card once it is on screen.
  useEffect(() => {
    if (hash) {
      highlightSection(hash);
    }
  }, [hash]);

  return (
    <div className="grid grid-flow-row gap-6">
      {ROWS.map((row) => (
        <div
          key={row[0].id}
          className={cn(
            'grid gap-6',
            row.length > 1 &&
              'grid-cols-[repeat(auto-fit,minmax(min(100%,21rem),1fr))]',
          )}
        >
          {row.map((section) => (
            <AuthenticationSectionBlock key={section.id} {...section} />
          ))}
        </div>
      ))}
    </div>
  );
}
