import { PLAN_TONES } from '@/components/layout/Header/OrganizationPlanBadge';
import { Badge } from '@/components/ui/v3/badge';
import { useIsPlatform } from '@/features/orgs/projects/common/hooks/useIsPlatform';
import { useCurrentOrg } from '@/features/orgs/projects/hooks/useCurrentOrg';
import { cn } from '@/lib/utils';

export default function ProTag() {
  const isPlatform = useIsPlatform();
  const { org } = useCurrentOrg();

  if (!isPlatform || !org?.plan?.isFree) {
    return null;
  }

  // The badge is decorative: screen readers hear the hidden text instead, so a
  // link reads as "Custom Domain (Pro feature)" rather than "Custom DomainPro".
  // The leading space keeps the name the same whether or not the browser adds
  // a space between the label and this text.
  return (
    <>
      <Badge
        aria-hidden="true"
        variant="outline"
        className={cn(PLAN_TONES.Pro, 'ml-1.5 h-5 shrink-0 px-1.5 text-2xs')}
      >
        Pro
      </Badge>
      <span className="sr-only">{' (Pro feature)'}</span>
    </>
  );
}
