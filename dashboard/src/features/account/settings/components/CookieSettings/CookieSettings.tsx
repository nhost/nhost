import * as RadioGroupPrimitive from '@radix-ui/react-radio-group';
import { ChartLine, Cookie, type LucideIcon } from 'lucide-react';
import { useState } from 'react';
import toast from 'react-hot-toast';
import {
  useCookieConsent,
  withdrawCookieConsent,
} from '@/components/common/CookieConsent';
import {
  SettingsCardContent,
  SettingsCardFooter,
  SettingsCardHeader,
} from '@/components/layout/SettingsCard';
import { Button } from '@/components/ui/v3/button';
import { TextLink } from '@/components/ui/v3/text-link';
import { AccountSettingsCard } from '@/features/account/settings/components/AccountSettingsCard';
import { getToastStyleProps } from '@/utils/constants/settings';

type CookieChoice = 'all' | 'essential';

const COOKIE_OPTIONS: {
  value: CookieChoice;
  title: string;
  description: string;
  icon: LucideIcon;
}[] = [
  {
    value: 'all',
    title: 'All cookies',
    description: 'Essential, plus analytics that help us improve Nhost.',
    icon: ChartLine,
  },
  {
    value: 'essential',
    title: 'Essential only',
    description: 'Only what Nhost needs to work.',
    icon: Cookie,
  },
];

function toCookieChoice(consent: boolean | null | undefined) {
  if (consent === true) {
    return 'all';
  }

  if (consent === false) {
    return 'essential';
  }

  return undefined;
}

export default function CookieSettings() {
  const [consent, setConsent] = useCookieConsent();
  const [selectedChoice, setSelectedChoice] = useState<CookieChoice>();

  const savedChoice = toCookieChoice(consent);
  const choice = selectedChoice ?? savedChoice;
  const isWithdrawing = consent === true && choice === 'essential';

  const handleSave = () => {
    if (isWithdrawing) {
      withdrawCookieConsent();
      return;
    }

    setConsent(choice === 'all');
    setSelectedChoice(undefined);
    toast.success(
      'Your cookie preferences have been saved.',
      getToastStyleProps(),
    );
  };

  return (
    <AccountSettingsCard>
      <SettingsCardHeader
        title="Cookies"
        description={
          <>
            Your choice applies to this browser, on nhost.io and the dashboard.{' '}
            <TextLink
              href="https://nhost.io/legal/cookies-policy"
              target="_blank"
              rel="noopener noreferrer"
              className="underline"
            >
              Cookie policy
            </TextLink>
          </>
        }
      />

      <SettingsCardContent>
        {/* Option cards instead of radio buttons: the same soft card
            selector as the plan and role pickers. Still a radio group, so
            arrow keys and screen readers work as before. */}
        <RadioGroupPrimitive.Root
          aria-label="Cookies"
          value={choice ?? ''}
          onValueChange={(value) =>
            setSelectedChoice(value === 'all' ? 'all' : 'essential')
          }
          className="grid gap-3 sm:grid-cols-2"
        >
          {COOKIE_OPTIONS.map(({ value, title, description, icon: Icon }) => (
            <RadioGroupPrimitive.Item
              key={value}
              value={value}
              className="group flex cursor-pointer items-start gap-3 rounded-lg border bg-muted/10 p-4 text-left transition-colors hover:border-primary/50 hover:bg-muted/20 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring data-[state=checked]:border-primary data-[state=checked]:bg-primary/[0.03]"
            >
              <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-md bg-muted">
                <Icon className="h-4 w-4 text-muted-foreground group-data-[state=checked]:text-primary" />
              </span>
              <span className="grid gap-0.5">
                <span className="font-medium">{title}</span>
                <span className="text-muted-foreground text-sm">
                  {description}
                </span>
              </span>
            </RadioGroupPrimitive.Item>
          ))}
        </RadioGroupPrimitive.Root>

        {isWithdrawing && (
          <p className="text-muted-foreground text-sm">
            Saving reloads the page, so analytics stop running.
          </p>
        )}
      </SettingsCardContent>

      <SettingsCardFooter>
        <Button
          onClick={handleSave}
          disabled={!choice || choice === savedChoice}
          className="w-full sm:w-auto"
        >
          Save
        </Button>
      </SettingsCardFooter>
    </AccountSettingsCard>
  );
}
