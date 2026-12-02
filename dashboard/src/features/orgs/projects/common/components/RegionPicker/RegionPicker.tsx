import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/v3/select';
import { cn } from '@/lib/utils';
import { getFlagEmoji } from '@/utils/getFlagEmoji';
import { LAND_MASK } from './landMask';
import {
  type Continent,
  getRegionLocation,
  getUtcOffset,
  type RegionLocation,
} from './regionLocations';

export interface RegionOption {
  id: string;
  city: string;
  country: string;
  code: string;
  disabled: boolean;
}

export interface RegionPickerProps {
  regions: RegionOption[];
  selectedId: string;
  onSelect: (id: string) => void;
  labelledBy: string;
}

interface Bounds {
  minLon: number;
  maxLon: number;
  minLat: number;
  maxLat: number;
}

// Width to height, in degrees. Wide enough to sit nicely in the form.
const MAP_ASPECT = 2.2;
const PAD_LON = 16;
const PAD_LAT = 12;
const MIN_LON_SPAN = 70;

const MASK_BOTTOM = LAND_MASK.top - LAND_MASK.rows * LAND_MASK.step;

/**
 * Only the part of the world that has regions, so a few regions in Europe
 * show Europe, not a whole world map with three dots on it.
 */
function getBounds(locations: RegionLocation[]): Bounds {
  const lons = locations.map((location) => location.lon);
  const lats = locations.map((location) => location.lat);
  let lonSpan = Math.max(
    Math.max(...lons) - Math.min(...lons) + PAD_LON * 2,
    MIN_LON_SPAN,
  );
  let latSpan = Math.max(...lats) - Math.min(...lats) + PAD_LAT * 2;

  if (lonSpan / latSpan > MAP_ASPECT) {
    latSpan = lonSpan / MAP_ASPECT;
  } else {
    lonSpan = latSpan * MAP_ASPECT;
  }
  lonSpan = Math.min(lonSpan, 360);
  latSpan = Math.min(latSpan, LAND_MASK.top - MASK_BOTTOM);

  const centerLon = (Math.max(...lons) + Math.min(...lons)) / 2;
  const centerLat = (Math.max(...lats) + Math.min(...lats)) / 2;
  const minLon = Math.min(
    Math.max(centerLon - lonSpan / 2, -180),
    180 - lonSpan,
  );
  const minLat = Math.min(
    Math.max(centerLat - latSpan / 2, MASK_BOTTOM),
    LAND_MASK.top - latSpan,
  );

  return {
    minLon,
    maxLon: minLon + lonSpan,
    minLat,
    maxLat: minLat + latSpan,
  };
}

let landBits: Uint8Array | null = null;

function isLand(row: number, col: number) {
  if (!landBits) {
    landBits = Uint8Array.from(atob(LAND_MASK.data), (char) =>
      char.charCodeAt(0),
    );
  }
  const index = row * LAND_MASK.cols + col;
  return ((landBits[index >> 3] >> (7 - (index & 7))) & 1) === 1;
}

/** One path of zero length strokes with round caps: a dot per land cell. */
function getDotsPath({ minLon, maxLon, minLat, maxLat }: Bounds) {
  const { step, top, left, cols, rows } = LAND_MASK;
  const parts: string[] = [];
  for (let row = 0; row < rows; row += 1) {
    const lat = top - step / 2 - row * step;
    if (lat < minLat || lat > maxLat) {
      continue;
    }
    for (let col = 0; col < cols; col += 1) {
      const lon = left + step / 2 + col * step;
      if (lon >= minLon && lon <= maxLon && isLand(row, col)) {
        parts.push(
          `M${(lon - minLon).toFixed(2)} ${(maxLat - lat).toFixed(2)}h0`,
        );
      }
    }
  }
  return parts.join('');
}

const CONTINENT_ORDER: (Continent | 'Other')[] = [
  'Americas',
  'Europe',
  'Middle East & Africa',
  'Asia Pacific',
  'Other',
];

export function RegionLabel({ region }: { region: RegionOption }) {
  const timeZone = getRegionLocation(region.city)?.timeZone;
  return (
    <span className="flex items-center gap-1.5">
      <span aria-hidden="true">{getFlagEmoji(region.code)}</span>
      <span className="font-medium">{region.city}</span>
      <span className="text-muted-foreground">
        {region.disabled ? 'Unavailable' : region.country}
      </span>
      {timeZone && !region.disabled && (
        <span className="text-muted-foreground">
          · {getUtcOffset(timeZone)}
        </span>
      )}
    </span>
  );
}

interface Point {
  x: number;
  y: number;
}

// Gap between a pin's center and its label, and the room kept around other
// pins so a label never covers one.
const LABEL_GAP = 14;
const PIN_CLEARANCE = 10;

/**
 * A label next to a pin. It tries above, below, then the sides and corners,
 * and takes the first spot that covers no other pin and stays inside the map
 * (or the one covering the fewest).
 */
function MapLabel({
  x,
  y,
  otherPins,
  selected,
  children,
}: {
  /** The pin, in percent of the map. */
  x: number;
  y: number;
  /** The other pins as "x,y" percent pairs joined by "|", a stable value. */
  otherPins: string;
  selected?: boolean;
  children: React.ReactNode;
}) {
  const ref = useRef<HTMLSpanElement>(null);
  const [position, setPosition] = useState<Point | null>(null);

  useLayoutEffect(() => {
    const label = ref.current;
    const container = label?.parentElement;
    if (!label || !container) {
      return undefined;
    }

    function place() {
      if (!label || !container) {
        return;
      }
      const width = container.clientWidth;
      const height = container.clientHeight;
      const w = label.offsetWidth;
      const h = label.offsetHeight;
      const cx = (x / 100) * width;
      const cy = (y / 100) * height;
      const pins = otherPins
        .split('|')
        .filter(Boolean)
        .map((pair) => {
          const [px, py] = pair.split(',').map(Number);
          return { x: (px / 100) * width, y: (py / 100) * height };
        });

      const candidates: Point[] = [
        { x: cx - w / 2, y: cy - h - LABEL_GAP },
        { x: cx - w / 2, y: cy + LABEL_GAP },
        { x: cx + LABEL_GAP, y: cy - h / 2 },
        { x: cx - w - LABEL_GAP, y: cy - h / 2 },
        { x: cx + LABEL_GAP / 2, y: cy - h - LABEL_GAP },
        { x: cx - w - LABEL_GAP / 2, y: cy - h - LABEL_GAP },
        { x: cx + LABEL_GAP / 2, y: cy + LABEL_GAP },
        { x: cx - w - LABEL_GAP / 2, y: cy + LABEL_GAP },
      ].map((candidate) => ({
        x: Math.min(Math.max(candidate.x, 4), width - w - 4),
        y: Math.min(Math.max(candidate.y, 4), height - h - 4),
      }));

      const covered = (candidate: Point) =>
        pins.filter(
          (pin) =>
            pin.x > candidate.x - PIN_CLEARANCE &&
            pin.x < candidate.x + w + PIN_CLEARANCE &&
            pin.y > candidate.y - PIN_CLEARANCE &&
            pin.y < candidate.y + h + PIN_CLEARANCE,
        ).length;
      // Clamping at the map edge can push a label back over its own pin,
      // which is worse than covering a neighbour.
      const coversOwnPin = (candidate: Point) =>
        cx > candidate.x - 6 &&
        cx < candidate.x + w + 6 &&
        cy > candidate.y - 6 &&
        cy < candidate.y + h + 6;
      const score = (candidate: Point) =>
        covered(candidate) * 2 + (coversOwnPin(candidate) ? 3 : 0);

      let best = candidates[0];
      let bestScore = score(best);
      for (const candidate of candidates.slice(1)) {
        const candidateScore = score(candidate);
        if (candidateScore < bestScore) {
          best = candidate;
          bestScore = candidateScore;
        }
      }
      setPosition(best);
    }

    place();
    const observer = new ResizeObserver(place);
    observer.observe(container);
    return () => observer.disconnect();
  }, [x, y, otherPins]);

  return (
    <span
      ref={ref}
      aria-hidden="true"
      style={
        position
          ? { left: position.x, top: position.y }
          : { left: 0, top: 0, visibility: 'hidden' }
      }
      className={cn(
        'pointer-events-none absolute flex items-center gap-1.5 whitespace-nowrap rounded-md border bg-background px-2 py-1 text-xs shadow-md',
        selected ? 'z-[5]' : 'z-30',
      )}
    >
      {children}
    </span>
  );
}

/**
 * Region selection: a dot map with a pin per region on larger screens, a
 * dropdown on phones where the pins would be too small to tap.
 */
export default function RegionPicker({
  regions,
  selectedId,
  onSelect,
  labelledBy,
}: RegionPickerProps) {
  const [hoveredId, setHoveredId] = useState<string | null>(null);
  const located = useMemo(
    () =>
      regions.flatMap((region) => {
        const location = getRegionLocation(region.city);
        return location ? [{ region, location }] : [];
      }),
    [regions],
  );
  const unlocated = regions.filter(
    (region) => !located.some((item) => item.region.id === region.id),
  );

  const bounds = useMemo(
    () =>
      located.length > 0
        ? getBounds(located.map((item) => item.location))
        : null,
    [located],
  );
  const dotsPath = useMemo(() => (bounds ? getDotsPath(bounds) : ''), [bounds]);

  const selected = located.find((item) => item.region.id === selectedId);
  const hovered =
    hoveredId === selectedId
      ? undefined
      : located.find((item) => item.region.id === hoveredId);

  const groups = CONTINENT_ORDER.map((continent) => ({
    continent,
    regions: regions.filter(
      (region) =>
        (getRegionLocation(region.city)?.continent ?? 'Other') === continent,
    ),
  })).filter((group) => group.regions.length > 0);

  function getPosition(location: RegionLocation) {
    if (!bounds) {
      return { x: 0, y: 0 };
    }
    return {
      x:
        ((location.lon - bounds.minLon) / (bounds.maxLon - bounds.minLon)) *
        100,
      y:
        ((bounds.maxLat - location.lat) / (bounds.maxLat - bounds.minLat)) *
        100,
    };
  }

  function getOtherPins(id: string) {
    return located
      .filter((item) => item.region.id !== id)
      .map((item) => {
        const { x, y } = getPosition(item.location);
        return `${x.toFixed(2)},${y.toFixed(2)}`;
      })
      .join('|');
  }

  const selectedPosition = selected ? getPosition(selected.location) : null;
  const hoveredPosition = hovered ? getPosition(hovered.location) : null;

  return (
    <>
      <div className="sm:hidden">
        <Select value={selectedId} onValueChange={onSelect}>
          <SelectTrigger aria-labelledby={labelledBy}>
            <SelectValue placeholder="Select a region" />
          </SelectTrigger>
          <SelectContent>
            {groups.map((group) => (
              <SelectGroup key={group.continent}>
                <SelectLabel>{group.continent}</SelectLabel>
                {group.regions.map((region) => (
                  <SelectItem
                    key={region.id}
                    value={region.id}
                    disabled={region.disabled}
                  >
                    <RegionLabel region={region} />
                  </SelectItem>
                ))}
              </SelectGroup>
            ))}
          </SelectContent>
        </Select>
      </div>

      <div
        role="radiogroup"
        aria-labelledby={labelledBy}
        className="hidden flex-col gap-2 sm:flex"
      >
        {bounds && (
          <div
            className="relative w-full overflow-hidden rounded-md border bg-muted/10"
            style={{
              aspectRatio: `${bounds.maxLon - bounds.minLon} / ${bounds.maxLat - bounds.minLat}`,
            }}
          >
            <svg
              aria-hidden="true"
              className="absolute inset-0 h-full w-full text-muted-foreground"
              viewBox={`0 0 ${bounds.maxLon - bounds.minLon} ${bounds.maxLat - bounds.minLat}`}
              preserveAspectRatio="none"
            >
              <path
                d={dotsPath}
                stroke="currentColor"
                strokeOpacity={0.15}
                strokeWidth={LAND_MASK.step * 0.5}
                strokeLinecap="round"
              />
            </svg>

            {located.map(({ region, location }) => {
              const { x, y } = getPosition(location);
              const isSelected = region.id === selectedId;
              return (
                // biome-ignore lint/a11y/useSemanticElements: custom radio-group option, not a native form control
                <button
                  key={region.id}
                  type="button"
                  role="radio"
                  aria-checked={isSelected}
                  aria-disabled={region.disabled}
                  aria-label={`${region.city}, ${region.country}${region.disabled ? ', unavailable' : ''}`}
                  onClick={() => {
                    if (!region.disabled) {
                      onSelect(region.id);
                    }
                  }}
                  onMouseEnter={() => setHoveredId(region.id)}
                  onMouseLeave={() => setHoveredId(null)}
                  onFocus={() => setHoveredId(region.id)}
                  onBlur={() => setHoveredId(null)}
                  style={{ left: `${x}%`, top: `${y}%` }}
                  className={cn(
                    'group absolute flex h-6 w-6 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full',
                    'focus:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                    region.disabled ? 'cursor-not-allowed' : 'cursor-pointer',
                    isSelected ? 'z-20' : 'z-10',
                  )}
                >
                  {isSelected && (
                    <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-success opacity-30" />
                  )}
                  <span
                    className={cn(
                      'relative rounded-full transition-all',
                      isSelected &&
                        'h-3.5 w-3.5 bg-success ring-4 ring-success/30',
                      !isSelected &&
                        region.disabled &&
                        'h-2 w-2 bg-muted-foreground ring-2 ring-background',
                      !isSelected &&
                        !region.disabled &&
                        'h-2.5 w-2.5 bg-primary ring-2 ring-background group-hover:scale-125',
                    )}
                  />
                </button>
              );
            })}

            {selected && selectedPosition && (
              <MapLabel
                x={selectedPosition.x}
                y={selectedPosition.y}
                otherPins={getOtherPins(selected.region.id)}
                selected
              >
                <RegionLabel region={selected.region} />
              </MapLabel>
            )}
            {hovered && hoveredPosition && (
              <MapLabel
                x={hoveredPosition.x}
                y={hoveredPosition.y}
                otherPins={getOtherPins(hovered.region.id)}
              >
                <RegionLabel region={hovered.region} />
              </MapLabel>
            )}
          </div>
        )}

        {/* Regions the map doesn't know where to put yet still get picked. */}
        {unlocated.length > 0 && (
          <div className="flex flex-wrap gap-2">
            {unlocated.map((region) => (
              // biome-ignore lint/a11y/useSemanticElements: custom radio-group option, not a native form control
              <button
                key={region.id}
                type="button"
                role="radio"
                aria-checked={region.id === selectedId}
                disabled={region.disabled}
                onClick={() => onSelect(region.id)}
                className={cn(
                  'rounded-md border px-2.5 py-1.5 text-sm transition-colors',
                  'focus:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                  'disabled:cursor-not-allowed disabled:opacity-50',
                  region.id === selectedId
                    ? 'border-primary'
                    : 'bg-muted/10 hover:border-primary/50 hover:bg-muted/20',
                )}
              >
                <RegionLabel region={region} />
              </button>
            ))}
          </div>
        )}
      </div>
    </>
  );
}
