import { Check } from 'lucide-react';
import { cn } from '@/lib/utils';
import { getFlagEmoji } from '@/utils/getFlagEmoji';
import { getRegionLocation, getUtcOffset } from './regionLocations';
import type { RegionSelectorProps } from './types';

const GROUPS = [
  'Americas',
  'Europe',
  'Asia Pacific',
  'Middle East & Africa',
  'Other',
];

export function RegionCardGroups({
  regions,
  selectedId,
  hoveredId,
  onSelect,
  onHover,
  disabled,
}: RegionSelectorProps) {
  return (
    <div
      role="radiogroup"
      aria-labelledby="region-label"
      className="flex flex-col gap-4"
    >
      {GROUPS.filter((group) =>
        regions.some(
          (region) =>
            (getRegionLocation(region.city)?.continent ?? 'Other') === group,
        ),
      ).map((group) => (
        <div key={group} className="flex flex-col gap-2">
          <span className="text-muted-foreground text-xs">{group}</span>
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            {regions
              .filter(
                (region) =>
                  (getRegionLocation(region.city)?.continent ?? 'Other') ===
                  group,
              )
              .map((region) => {
                const isSelected = region.id === selectedId;
                const isHovered = region.id === hoveredId;
                const timeZone = getRegionLocation(region.city)?.timeZone;
                return (
                  // biome-ignore lint/a11y/useSemanticElements: card selector
                  <button
                    key={region.id}
                    type="button"
                    role="radio"
                    aria-checked={isSelected}
                    disabled={region.disabled || disabled}
                    onClick={() => onSelect(region.id)}
                    onMouseEnter={() => onHover(region.id)}
                    onMouseLeave={() => onHover(null)}
                    className={cn(
                      'flex items-center gap-3 rounded-md border bg-muted/10 px-3 py-2 text-left transition-colors',
                      'focus:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                      'disabled:cursor-not-allowed',
                      region.disabled && 'opacity-50',
                      isSelected && 'border-primary',
                      !isSelected &&
                        !region.disabled &&
                        'hover:border-primary/50 hover:bg-muted/20',
                      !isSelected &&
                        isHovered &&
                        !region.disabled &&
                        'border-primary/50 bg-muted/20',
                    )}
                  >
                    <span aria-hidden="true" className="text-xl leading-none">
                      {getFlagEmoji(region.code)}
                    </span>
                    <span className="flex min-w-0 flex-1 flex-col">
                      <span className="truncate font-medium text-sm">
                        {region.city}
                      </span>
                      <span className="truncate text-muted-foreground text-xs">
                        {region.disabled
                          ? 'Unavailable'
                          : `${region.country}${timeZone ? ` · ${getUtcOffset(timeZone)}` : ''}`}
                      </span>
                    </span>
                    {isSelected && (
                      <Check className="h-4 w-4 shrink-0 text-primary" />
                    )}
                  </button>
                );
              })}
          </div>
        </div>
      ))}
    </div>
  );
}
