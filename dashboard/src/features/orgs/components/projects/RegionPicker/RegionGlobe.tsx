import { LocateFixed } from 'lucide-react';
import {
  useEffect,
  useEffectEvent,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import toast from 'react-hot-toast';
import { Button } from '@/components/ui/v3/button';
import { Spinner } from '@/components/ui/v3/spinner';
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/v3/tooltip';
import { cn } from '@/lib/utils';
import { getFlagEmoji } from '@/utils/getFlagEmoji';
import { getToastStyleProps } from '@/utils/toast';
import type { Rotation } from './globeGeometry';
import { distanceBetween, geometry, project } from './globeGeometry';
import { getRegionLocation } from './regionLocations';
import type { RegionSelectorProps } from './types';
import { useGlobeCanvas } from './useGlobeCanvas';
import { useGlobeMotion } from './useGlobeMotion';
import { useStars } from './useStars';

interface RegionGlobeProps extends RegionSelectorProps {
  locating: boolean;
  onLocatingChange: (locating: boolean) => void;
}

function useGlobeSize() {
  const containerRef = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ width: 0, height: 0 });
  // Size of the panel.
  useLayoutEffect(() => {
    const element = containerRef.current;
    if (!element) {
      return undefined;
    }
    const observer = new ResizeObserver(() =>
      setSize({ width: element.clientWidth, height: element.clientHeight }),
    );
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  return { containerRef, size };
}
function useClosestRegion({
  regions,
  onSelect,
  locating,
  onLocatingChange,
}: RegionGlobeProps) {
  const selectClosest = useEffectEvent((position: GeolocationPosition) =>
    selectNearest(position, regions, onSelect),
  );
  useEffect(() => {
    if (!locating) {
      return undefined;
    }
    if (!navigator.geolocation) {
      onLocatingChange(false);
      toast.error(
        "This browser can't share your location. Pick a region instead.",
        getToastStyleProps(),
      );
      return undefined;
    }

    // getCurrentPosition cannot be aborted. Ignore callbacks after a manual
    // pick, form submission, or unmount.
    let cancelled = false;
    navigator.geolocation.getCurrentPosition(
      (position) => {
        if (cancelled) {
          return;
        }
        onLocatingChange(false);
        selectClosest(position);
      },
      (error) => {
        if (cancelled) {
          return;
        }
        onLocatingChange(false);
        toast.error(
          error.code === error.PERMISSION_DENIED
            ? 'Location access is off. Pick a region instead.'
            : "Couldn't find your location. Pick a region instead.",
          getToastStyleProps(),
        );
      },
      { timeout: 10000, maximumAge: 10 * 60 * 1000 },
    );
    return () => {
      cancelled = true;
    };
  }, [locating, onLocatingChange]);
}
function LocateButton({
  disabled,
  locating,
  onLocatingChange,
}: RegionGlobeProps) {
  return (
    <div className="absolute top-0 right-0 z-40">
      <Tooltip>
        <TooltipTrigger asChild>
          <Button
            type="button"
            variant="outline"
            size="icon"
            aria-label="Closest to me"
            disabled={disabled || locating}
            onPointerDown={(event) => event.stopPropagation()}
            onClick={() => onLocatingChange(true)}
          >
            {locating ? <Spinner className="size-4" /> : <LocateFixed />}
          </Button>
        </TooltipTrigger>
        <TooltipContent>Closest to me</TooltipContent>
      </Tooltip>
    </div>
  );
}
function PinDot({
  isSelected,
  isHovered,
  disabled,
}: {
  isSelected: boolean;
  isHovered: boolean;
  disabled: boolean;
}) {
  return (
    <>
      {isSelected && (
        <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-success opacity-30 motion-reduce:animate-none" />
      )}
      <span
        className={cn(
          'relative rounded-full transition-all',
          isSelected && 'h-3.5 w-3.5 bg-success ring-4 ring-success/30',
          !isSelected &&
            disabled &&
            'h-2 w-2 bg-muted-foreground ring-2 ring-background',
          !isSelected &&
            !disabled &&
            'h-2.5 w-2.5 bg-primary ring-2 ring-background group-hover:scale-125',
          !isSelected && isHovered && !disabled && 'scale-150',
        )}
      />
    </>
  );
}
function visiblePins(
  regions: RegionSelectorProps['regions'],
  size: ReturnType<typeof useGlobeSize>['size'],
  rot: Rotation,
) {
  const { cx, cy, radius } = geometry(size);
  // Pins rotate out of the DOM, so only the stable region cards take focus.
  return regions.flatMap((region) => {
    const pinLocation = getRegionLocation(region.city);
    if (!pinLocation || radius <= 0) {
      return [];
    }
    const { x, y, depth } = project(
      pinLocation.lat,
      pinLocation.lon,
      rot,
      radius,
    );
    if (depth <= 0.12) {
      return [];
    }
    return [{ region, x: cx + x, y: cy + y }];
  });
}
function GlobePins({
  props,
  motion,
  size,
}: {
  props: RegionSelectorProps;
  motion: ReturnType<typeof useGlobeMotion>;
  size: ReturnType<typeof useGlobeSize>['size'];
}) {
  const { regions, selectedId, hoveredId, onSelect, onHover, disabled } = props;
  const { rot, movedRef, setPinHoverId } = motion;
  const pins = visiblePins(regions, size, rot);
  return (
    <div aria-hidden="true">
      {pins.map(({ region, x, y }) => {
        const isSelected = region.id === selectedId;
        const isHovered = region.id === hoveredId;
        return (
          <div key={region.id}>
            <button
              type="button"
              disabled={disabled || region.disabled}
              aria-label={`${region.city}, ${region.country}`}
              tabIndex={-1}
              onMouseDown={(event) => event.preventDefault()}
              onClick={(event) => {
                if (!event.detail || !movedRef.current) {
                  onSelect(region.id);
                }
              }}
              onMouseEnter={() => {
                setPinHoverId(region.id);
                onHover(region.id);
              }}
              onMouseLeave={() => {
                setPinHoverId(null);
                onHover(null);
              }}
              style={{ left: x, top: y }}
              className={cn(
                'group absolute flex h-6 w-6 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full',
                region.disabled
                  ? 'z-0 cursor-not-allowed'
                  : 'z-10 cursor-pointer',
                isSelected && 'z-20',
              )}
            >
              <PinDot
                isSelected={isSelected}
                isHovered={isHovered}
                disabled={region.disabled}
              />
            </button>
            {(isHovered || isSelected) && (
              <span
                style={{ left: x, top: y - 16 }}
                className={cn(
                  'pointer-events-none absolute flex -translate-x-1/2 -translate-y-full items-center gap-1.5 whitespace-nowrap rounded-md border bg-background px-2 py-1 text-xs shadow-md',
                  'z-30',
                )}
              >
                <span>{getFlagEmoji(region.code)}</span>
                <span className="font-medium">{region.city}</span>
                <span className="text-muted-foreground">
                  {region.disabled ? 'Unavailable' : region.country}
                </span>
              </span>
            )}
          </div>
        );
      })}
    </div>
  );
}
export function RegionGlobe(props: RegionGlobeProps) {
  const { size, containerRef } = useGlobeSize();
  const motion = useGlobeMotion(props, geometry(size).radius);
  const {
    handlePointerDown,
    handlePointerMove,
    handlePointerUp,
    dragging,
    movedRef,
  } = motion;
  const canvasRef = useGlobeCanvas(size, motion.rot);
  const starsRef = useStars(size, motion.rotRef, motion.reducedMotion);
  useClosestRegion(props);
  return (
    <div
      ref={containerRef}
      onPointerDown={handlePointerDown}
      onPointerMove={handlePointerMove}
      onPointerUp={handlePointerUp}
      onPointerCancel={handlePointerUp}
      onPointerLeave={() => {
        if (!movedRef.current) {
          handlePointerUp();
        }
      }}
      className={cn(
        'relative h-full max-h-[40rem] min-h-[30rem] w-full touch-none select-none',
        dragging ? 'cursor-grabbing' : 'cursor-grab',
      )}
    >
      <div aria-hidden="true" className="absolute inset-0">
        <canvas
          ref={starsRef}
          className="h-full w-full text-muted-foreground"
        />
      </div>
      <canvas
        ref={canvasRef}
        aria-label="World globe"
        className="absolute inset-0 h-full w-full text-muted-foreground"
      />

      <LocateButton {...props} />
      <GlobePins props={props} motion={motion} size={size} />
    </div>
  );
}

function selectNearest(
  { coords }: GeolocationPosition,
  regions: RegionSelectorProps['regions'],
  onSelect: RegionSelectorProps['onSelect'],
) {
  const here = { lat: coords.latitude, lon: coords.longitude };
  let closest: { id: string; distance: number } | null = null;
  for (const region of regions) {
    const where = getRegionLocation(region.city);
    if (region.disabled || !where) {
      continue;
    }
    const distance = distanceBetween(here, where);
    if (!closest || distance < closest.distance) {
      closest = { id: region.id, distance };
    }
  }
  if (closest) {
    onSelect(closest.id);
  }
}
