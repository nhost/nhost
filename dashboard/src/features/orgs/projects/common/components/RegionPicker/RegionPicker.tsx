import { MapPin } from 'lucide-react';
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

interface Point {
  x: number;
  y: number;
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

/** The land cells inside the bounds, in degrees from its top left corner. */
function getDots({ minLon, maxLon, minLat, maxLat }: Bounds) {
  const { step, top, left, cols, rows } = LAND_MASK;
  const dots: Point[] = [];
  for (let row = 0; row < rows; row += 1) {
    const lat = top - step / 2 - row * step;
    if (lat < minLat || lat > maxLat) {
      continue;
    }
    for (let col = 0; col < cols; col += 1) {
      const lon = left + step / 2 + col * step;
      if (lon >= minLon && lon <= maxLon && isLand(row, col)) {
        dots.push({ x: lon - minLon, y: maxLat - lat });
      }
    }
  }
  return dots;
}

// The whole world, whatever regions exist, minus Antarctica and the high
// Arctic: at this resolution its small islands only show up as stray dots.
const MAP_TOP = 72;
// Cuts off the tip of South America: the southernmost regions (Sydney,
// São Paulo) still have room below them for their label.
const MAP_BOTTOM = -46;
// Rows sit a touch closer than columns, so the map is a little less tall.
// Too slight to read as stretched.
const MAP_SQUASH = 0.94;

const WORLD: Bounds = {
  minLon: LAND_MASK.left,
  maxLon: LAND_MASK.left + LAND_MASK.cols * LAND_MASK.step,
  minLat: MAP_BOTTOM,
  maxLat: MAP_TOP,
};

const WORLD_DOTS = getDots(WORLD);

const CONTINENT_ORDER: (Continent | 'Other')[] = [
  'Americas',
  'Europe',
  'Middle East & Africa',
  'Asia Pacific',
  'Other',
];

function RegionLabel({ region }: { region: RegionOption }) {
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
 * The land dots, drawn on a canvas with every dot snapped to a whole screen
 * pixel. As tiny SVG dots they landed between pixels, so rows rounded to
 * uneven gaps and the coastlines looked broken. Redrawn on resize and when
 * the theme changes, in the muted text color.
 */
function DotMap() {
  const ref = useRef<HTMLCanvasElement>(null);

  useLayoutEffect(() => {
    const canvas = ref.current;
    if (!canvas) {
      return undefined;
    }

    function draw() {
      const context = canvas?.getContext('2d');
      if (!canvas || !context) {
        return;
      }
      const ratio = window.devicePixelRatio || 1;
      const width = Math.round(canvas.clientWidth * ratio);
      const height = Math.round(canvas.clientHeight * ratio);
      canvas.width = width;
      canvas.height = height;

      const scale = width / (WORLD.maxLon - WORLD.minLon);
      const radius = Math.max((LAND_MASK.step * scale) / 4, ratio * 0.75);
      context.clearRect(0, 0, width, height);
      context.fillStyle = getComputedStyle(canvas).color;
      context.globalAlpha = 0.15;
      context.beginPath();
      for (const dot of WORLD_DOTS) {
        const x = Math.round(dot.x * scale);
        const y = Math.round(dot.y * scale * MAP_SQUASH);
        context.moveTo(x + radius, y);
        context.arc(x, y, radius, 0, Math.PI * 2);
      }
      context.fill();
    }

    draw();
    const resize = new ResizeObserver(draw);
    resize.observe(canvas);
    const theme = new MutationObserver(draw);
    theme.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['class'],
    });
    return () => {
      resize.disconnect();
      theme.disconnect();
    };
  }, []);

  return (
    <div aria-hidden="true" className="absolute inset-0">
      <canvas ref={ref} className="h-full w-full text-muted-foreground" />
    </div>
  );
}

/**
 * Region selection: a dot map with a pin per region on desktop, a dropdown on
 * phones, tablets and any touch screen, where the pins are too small to tap.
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
    return {
      x: ((location.lon - WORLD.minLon) / (WORLD.maxLon - WORLD.minLon)) * 100,
      y: ((WORLD.maxLat - location.lat) / (WORLD.maxLat - WORLD.minLat)) * 100,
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
      <div className="lg:hidden [@media(pointer:coarse)]:block">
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
        className="hidden flex-col gap-2 lg:flex [@media(pointer:coarse)]:hidden"
      >
        <div
          className="relative w-full overflow-hidden rounded-md border bg-muted/10"
          style={{
            aspectRatio: `${WORLD.maxLon - WORLD.minLon} / ${(WORLD.maxLat - WORLD.minLat) * MAP_SQUASH}`,
          }}
        >
          {!selectedId && (
            <span className="pointer-events-none absolute top-1/2 left-1/2 z-30 flex -translate-x-1/2 -translate-y-1/2 items-center gap-2 whitespace-nowrap rounded-lg border border-primary/50 bg-background px-4 py-2.5 font-medium text-sm shadow-lg">
              <MapPin className="h-4 w-4 shrink-0 animate-pin-bob text-primary" />
              Pick your region
            </span>
          )}
          <DotMap />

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
                  'group absolute flex -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full',
                  'focus:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                  // Pins can sit close (London and Frankfurt). Unavailable
                  // ones get a smaller hit area and sit underneath, so their
                  // invisible edge never swallows a click meant for a
                  // neighbour you can pick.
                  region.disabled
                    ? 'z-0 h-4 w-4 cursor-not-allowed'
                    : 'z-10 h-6 w-6 cursor-pointer',
                  isSelected && 'z-20',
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
