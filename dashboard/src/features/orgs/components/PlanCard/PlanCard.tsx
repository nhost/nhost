import { Check } from 'lucide-react';
import type { ComponentPropsWithRef, ReactNode } from 'react';
import { Badge } from '@/components/ui/v3/badge';
import { FormControl, FormLabel } from '@/components/ui/v3/form';
import { RadioGroupItem } from '@/components/ui/v3/radio-group';
import { cn } from '@/lib/utils';

export interface PlanCardProps
  extends Omit<ComponentPropsWithRef<'label'>, 'children'> {
  /**
   * Radio value of this plan. Leave it out for a card that only links
   * somewhere (for example Enterprise, which is contact only).
   */
  value?: string;
  name: string;
  /** Main price text, for example `Free`, `$25` or `Custom`. */
  price?: string;
  /** Adds `/month` after the price (`month` on compact cards). */
  isMonthly?: boolean;
  description?: string;
  /** Feature list under a divider. Not shown on compact cards. */
  highlights?: string[];
  isSelected?: boolean;
  isCurrent?: boolean;
  disabled?: boolean;
  /**
   * One row per plan with less information, for narrow dialogs: details on
   * the left, price (or `children`) on the right.
   */
  compact?: boolean;
  children?: ReactNode;
}

function PlanHighlightList({
  highlights,
  isSelected,
}: {
  highlights: string[];
  isSelected: boolean;
}) {
  return (
    <ul className="mt-4 space-y-2.5 border-t pt-4">
      {highlights.map((highlight) => (
        <li
          key={highlight}
          className="flex items-start gap-2.5 font-normal text-sm leading-snug"
        >
          <span
            className={cn(
              'mt-0.5 grid h-4 w-4 shrink-0 place-items-center rounded-full',
              isSelected
                ? 'bg-primary text-on-solid'
                : 'bg-muted text-muted-foreground',
            )}
          >
            <Check className="h-2.5 w-2.5" strokeWidth={3.5} />
          </span>
          <span>{highlight}</span>
        </li>
      ))}
    </ul>
  );
}

function PlanPrice({
  price,
  isMonthly,
  compact,
}: {
  price: string;
  isMonthly: boolean;
  compact: boolean;
}) {
  return (
    <div
      className={cn(
        'flex shrink-0',
        compact ? 'flex-col items-end' : 'mt-3 items-baseline gap-1',
      )}
    >
      <span
        className={cn(
          'font-semibold tracking-tight',
          compact ? 'text-xl' : 'text-3xl',
        )}
      >
        {price}
      </span>
      {isMonthly && (
        <span
          className={cn(
            'text-muted-foreground',
            compact ? 'text-xs' : 'text-sm',
          )}
        >
          {compact ? 'month' : '/month'}
        </span>
      )}
    </div>
  );
}

function PlanHeading({
  name,
  compact,
  isCurrent,
  value,
  disabled,
}: Pick<
  PlanCardProps,
  'name' | 'compact' | 'isCurrent' | 'value' | 'disabled'
>) {
  return (
    <div
      className={cn(
        'flex flex-wrap gap-2',
        compact ? 'items-center' : 'items-start justify-between',
      )}
    >
      <span className={cn('font-semibold', compact ? 'text-sm' : 'text-base')}>
        {name}
      </span>
      {isCurrent && (
        <Badge variant="secondary" className="uppercase tracking-wide">
          Current
        </Badge>
      )}
      {value !== undefined && (
        <FormControl>
          <RadioGroupItem
            aria-label={name}
            value={value}
            disabled={disabled}
            className="sr-only"
          />
        </FormControl>
      )}
    </div>
  );
}

/**
 * Selectable plan card used by the upgrade and new organization dialogs.
 * Selection is shown by the card border; the radio input stays in the
 * markup for keyboard and screen reader users but is visually hidden.
 * Must be rendered inside a `RadioGroup` and a `FormItem` when `value` is set.
 */
export default function PlanCard({
  value,
  name,
  price,
  isMonthly = false,
  description,
  highlights,
  isSelected = false,
  isCurrent = false,
  disabled = false,
  compact = false,
  className,
  children,
  ref,
  ...props
}: PlanCardProps) {
  const isSelectable = value !== undefined;
  const isIdle = !isCurrent && !isSelected && !disabled;

  const cardClassName = cn(
    'relative flex border font-normal leading-normal transition-all duration-200',
    compact
      ? 'w-full flex-row items-center justify-between gap-4 rounded-lg p-3'
      : 'h-full flex-col rounded-xl p-4',
    isSelectable &&
      'cursor-pointer has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring has-[:focus-visible]:ring-offset-2 has-[:focus-visible]:ring-offset-background',
    {
      'bg-muted/30': isCurrent,
      'cursor-not-allowed': isSelectable && (isCurrent || disabled),
      'border-primary bg-primary/[0.03]': !isCurrent && isSelected,
      'bg-muted/10': isIdle,
      'hover:border-primary/50 hover:bg-muted/20': isSelectable && isIdle,
    },
    // Compact cards sit inside a tinted container, so they keep a solid
    // background in every state to stand out from it.
    compact && 'bg-background hover:bg-background',
    className,
  );

  const heading = (
    <PlanHeading
      name={name}
      compact={compact}
      isCurrent={isCurrent}
      value={value}
      disabled={disabled}
    />
  );

  const priceBlock = price && (
    <PlanPrice price={price} isMonthly={isMonthly} compact={compact} />
  );

  const content = compact ? (
    <>
      <div className="flex min-w-0 flex-col gap-1">
        {heading}
        {description && (
          <p className="text-muted-foreground text-xs leading-snug">
            {description}
          </p>
        )}
      </div>
      {priceBlock}
      {children}
    </>
  ) : (
    <>
      {heading}
      {priceBlock}
      {description && (
        <p className="mt-2 text-muted-foreground text-sm leading-snug">
          {description}
        </p>
      )}
      {highlights && highlights.length > 0 && (
        <PlanHighlightList highlights={highlights} isSelected={isSelected} />
      )}
      {children}
    </>
  );

  if (!isSelectable) {
    return <div className={cardClassName}>{content}</div>;
  }

  return (
    <FormLabel ref={ref} className={cardClassName} {...props}>
      {content}
    </FormLabel>
  );
}
