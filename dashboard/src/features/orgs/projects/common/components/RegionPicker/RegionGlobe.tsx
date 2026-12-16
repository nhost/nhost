import { LocateFixed } from 'lucide-react';
import type { PointerEvent as ReactPointerEvent } from 'react';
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
import { getToastStyleProps } from '@/utils/constants/settings';
import { getFlagEmoji } from '@/utils/getFlagEmoji';
import { LAND_MASK } from './landMask';
import { getRegionLocation } from './regionLocations';
import type { RegionSelectorProps } from './types';

interface Rotation {
  lon: number;
  lat: number;
}

const DEG = Math.PI / 180;

let landPoints: { lat: number; lon: number }[] | null = null;

function getLandPoints() {
  if (landPoints) {
    return landPoints;
  }
  const bits = Uint8Array.from(atob(LAND_MASK.data), (char) =>
    char.charCodeAt(0),
  );
  const points: { lat: number; lon: number }[] = [];
  for (let row = 0; row < LAND_MASK.rows; row += 1) {
    const lat = LAND_MASK.top - LAND_MASK.step / 2 - row * LAND_MASK.step;
    for (let col = 0; col < LAND_MASK.cols; col += 1) {
      const index = row * LAND_MASK.cols + col;
      if (((bits[index >> 3] >> (7 - (index & 7))) & 1) === 1) {
        points.push({
          lat,
          lon: LAND_MASK.left + LAND_MASK.step / 2 + col * LAND_MASK.step,
        });
      }
    }
  }
  landPoints = points;
  return points;
}

/** Orthographic projection: x, y from the globe center, depth 1 = facing you. */
function project(lat: number, lon: number, rot: Rotation, radius: number) {
  const phi = lat * DEG;
  const lambda = (lon - rot.lon) * DEG;
  const phi0 = rot.lat * DEG;
  const depth =
    Math.sin(phi0) * Math.sin(phi) +
    Math.cos(phi0) * Math.cos(phi) * Math.cos(lambda);
  return {
    x: radius * Math.cos(phi) * Math.sin(lambda),
    y:
      -radius *
      (Math.cos(phi0) * Math.sin(phi) -
        Math.sin(phi0) * Math.cos(phi) * Math.cos(lambda)),
    depth,
  };
}

// Faint stars around the globe, the same every time (seeded). Positions are
// in globe radii, spread over a 4 × 4 field that wraps around as the stars
// drift, so the field never runs out. They fade with distance from the globe,
// so space fades into the card instead of filling it.
const STAR_FIELD = 4;
const STARS = (() => {
  let seed = 7;
  const random = () => {
    seed = (seed * 16807) % 2147483647;
    return seed / 2147483647;
  };
  return Array.from({ length: 360 }, () => ({
    x: (random() - 0.5) * STAR_FIELD,
    y: (random() - 0.5) * STAR_FIELD,
    size: 0.4 + random() * 0.8,
    alpha: 0.3 + random() * 0.6,
    // About 1 in 5 twinkles: slow, a few seconds a cycle, never fully off.
    twinkle: random() < 0.2 ? 2500 + random() * 3500 : 0,
    phase: random() * Math.PI * 2,
  }));
})();
// How far the stars drift compared with the globe's surface: far away.
const STAR_PARALLAX = 0.12;

function wrap(value: number) {
  const half = STAR_FIELD / 2;
  return ((((value + half) % STAR_FIELD) + STAR_FIELD) % STAR_FIELD) - half;
}

/** Angle between two places on the globe, in radians. */
function distanceBetween(
  a: { lat: number; lon: number },
  b: { lat: number; lon: number },
) {
  const cosine =
    Math.sin(a.lat * DEG) * Math.sin(b.lat * DEG) +
    Math.cos(a.lat * DEG) *
      Math.cos(b.lat * DEG) *
      Math.cos((a.lon - b.lon) * DEG);
  return Math.acos(clamp(cosine, -1, 1));
}

function clamp(value: number, min: number, max: number) {
  return Math.min(Math.max(value, min), max);
}

interface RegionGlobeProps extends RegionSelectorProps {
  locating: boolean;
  onLocatingChange: (locating: boolean) => void;
}

export function RegionGlobe({
  regions,
  locating,
  onLocatingChange,
  disabled,
  selectedId,
  hoveredId,
  onSelect,
  onHover,
}: RegionGlobeProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const starsRef = useRef<HTMLCanvasElement>(null);
  const [size, setSize] = useState({ width: 0, height: 0 });
  const rotRef = useRef<Rotation>({ lon: -20, lat: 22 });
  const [rot, setRot] = useState<Rotation>(rotRef.current);
  const dragRef = useRef<{ x: number; y: number } | null>(null);
  const movedRef = useRef(false);
  const [draggedSelection, setDraggedSelection] = useState<string | null>(null);
  const [interacted, setInteracted] = useState(false);
  const [dragging, setDragging] = useState(false);
  // Throw: after a drag the globe keeps rolling and slows down by itself.
  const velocityRef = useRef({ lon: 0, lat: 0, time: 0 });
  const spinFrameRef = useRef(0);
  const [spinning, setSpinning] = useState(false);
  // Pin hovered on the globe itself: the globe must not turn under the cursor.
  const [pinHoverId, setPinHoverId] = useState<string | null>(null);
  const selected = regions.find((region) => region.id === selectedId);
  const listHovered =
    hoveredId && hoveredId !== pinHoverId
      ? regions.find((region) => region.id === hoveredId)
      : undefined;
  const hoverLocation = listHovered && getRegionLocation(listHovered.city);
  const selectedLocation = selected && getRegionLocation(selected.city);
  // Hovering a card in the list turns the globe to it; otherwise the pick.
  const location = hoverLocation || selectedLocation;
  const [reducedMotion, setReducedMotion] = useState(true);
  useEffect(() => {
    const query = window.matchMedia('(prefers-reduced-motion: reduce)');
    const sync = () => setReducedMotion(query.matches);
    sync();
    query.addEventListener('change', sync);
    return () => query.removeEventListener('change', sync);
  }, []);

  // Room on the left and right so the globe doesn't touch the card's edges.
  const radius = Math.min(size.width * 0.37, size.height * 0.42);
  const cx = size.width / 2;
  const cy = size.height / 2;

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

  useEffect(() => {
    setDraggedSelection((previous) =>
      previous === selectedId ? previous : null,
    );
  }, [selectedId]);

  const visible = radius > 0;
  useEffect(() => {
    if (
      !visible ||
      dragging ||
      (!hoverLocation && (spinning || draggedSelection === selectedId)) ||
      (!location && (selectedId || interacted || reducedMotion))
    ) {
      return undefined;
    }
    // Hovering a card stops a roll and turns to that card's city.
    cancelAnimationFrame(spinFrameRef.current);
    setSpinning(false);
    const from = rotRef.current;
    const start = performance.now();
    const diff = location
      ? ((((location.lon - from.lon) % 360) + 540) % 360) - 180
      : 0;
    let frame = 0;
    function tick(now: number) {
      const elapsed = now - start;
      const progress = reducedMotion ? 1 : clamp(elapsed / 900, 0, 1);
      const eased = 1 - (1 - progress) ** 3;
      rotRef.current = location
        ? {
            lon: from.lon + diff * eased,
            lat:
              from.lat +
              (clamp(location.lat * 0.75, -30, 45) - from.lat) * eased,
          }
        : { ...from, lon: from.lon - elapsed * 0.0048 };
      setRot(rotRef.current);
      if (!location || progress < 1) {
        frame = requestAnimationFrame(tick);
      }
    }
    frame = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(frame);
  }, [
    visible,
    location,
    hoverLocation,
    selectedId,
    reducedMotion,
    interacted,
    dragging,
    spinning,
    draggedSelection,
  ]);

  useEffect(() => () => cancelAnimationFrame(spinFrameRef.current), []);

  // Stars on their own canvas behind the globe, so twinkling doesn't redraw
  // the land. They drift a little when the globe turns, and twinkle slowly.
  // With reduced motion they're drawn once and stay still.
  useEffect(() => {
    const canvas = starsRef.current;
    const context = canvas?.getContext('2d');
    if (!canvas || !context || radius <= 0) {
      return undefined;
    }
    const ratio = window.devicePixelRatio || 1;
    canvas.width = Math.round(size.width * ratio);
    canvas.height = Math.round(size.height * ratio);
    let color = getComputedStyle(canvas).color;
    let frame = 0;
    let lastDraw = 0;

    function draw(now: number) {
      if (!canvas || !context) {
        return;
      }
      context.setTransform(ratio, 0, 0, ratio, 0, 0);
      context.clearRect(0, 0, size.width, size.height);
      context.fillStyle = color;
      const turn = reducedMotion ? { lon: 0, lat: 0 } : rotRef.current;
      const shiftX = -turn.lon * DEG * STAR_PARALLAX;
      const shiftY = turn.lat * DEG * STAR_PARALLAX;
      for (const star of STARS) {
        const sx = wrap(star.x + shiftX);
        const sy = wrap(star.y + shiftY);
        const distance = Math.hypot(sx, sy);
        // Hidden behind the globe, or too far out to show.
        if (distance < 1.06 || distance > 1.96) {
          continue;
        }
        const x = cx + sx * radius;
        const y = cy + sy * radius;
        // Fade out near the panel's edges, so no star is cut in half.
        const edge = Math.min(x, y, size.width - x, size.height - y);
        if (edge <= 0) {
          continue;
        }
        const twinkle =
          star.twinkle && !reducedMotion
            ? 0.6 +
              0.4 * Math.sin((now / star.twinkle) * Math.PI * 2 + star.phase)
            : 1;
        context.globalAlpha =
          star.alpha *
          twinkle *
          (1 - (distance - 1.06) / 0.9) ** 1.4 *
          Math.min(edge / 48, 1);
        context.beginPath();
        context.arc(x, y, star.size, 0, Math.PI * 2);
        context.fill();
      }
    }

    if (reducedMotion) {
      draw(0);
      return undefined;
    }
    function tick(now: number) {
      // About 30 frames a second is plenty for slow stars.
      if (now - lastDraw > 32) {
        if (now - lastDraw > 1000) {
          color = getComputedStyle(canvas as HTMLCanvasElement).color;
        }
        lastDraw = now;
        draw(now);
      }
      frame = requestAnimationFrame(tick);
    }
    frame = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(frame);
  }, [size, radius, cx, cy, reducedMotion]);

  // Land dots, redrawn on every turn. Colors come from the theme tokens.
  useLayoutEffect(() => {
    const canvas = canvasRef.current;
    const context = canvas?.getContext('2d');
    if (!canvas || !context || radius <= 0) {
      return;
    }
    const ratio = window.devicePixelRatio || 1;
    const width = Math.round(size.width * ratio);
    const height = Math.round(size.height * ratio);
    if (canvas.width !== width) {
      canvas.width = width;
    }
    if (canvas.height !== height) {
      canvas.height = height;
    }
    context.setTransform(ratio, 0, 0, ratio, 0, 0);
    context.clearRect(0, 0, size.width, size.height);
    const styles = getComputedStyle(canvas);
    const color = styles.color;
    const primary = styles.getPropertyValue('--primary').trim();

    // A soft glow of atmosphere at the rim.
    if (primary) {
      // Only outside the rim, so the globe itself keeps its own color.
      const glow = context.createRadialGradient(
        cx,
        cy,
        radius,
        cx,
        cy,
        radius * 1.1,
      );
      glow.addColorStop(0, `hsl(${primary} / 0.05)`);
      glow.addColorStop(1, `hsl(${primary} / 0)`);
      context.globalAlpha = 1;
      context.fillStyle = glow;
      context.beginPath();
      context.arc(cx, cy, radius * 1.1, 0, Math.PI * 2);
      context.arc(cx, cy, radius, 0, Math.PI * 2, true);
      context.fill();
    }

    // The sphere: lit from the top left, darker toward the rim, so it reads
    // as a ball and not a flat disc.
    const shade = context.createRadialGradient(
      cx - radius * 0.35,
      cy - radius * 0.4,
      radius * 0.1,
      cx,
      cy,
      radius,
    );
    shade.addColorStop(0, 'transparent');
    shade.addColorStop(1, color);
    context.beginPath();
    context.arc(cx, cy, radius, 0, Math.PI * 2);
    context.fillStyle = color;
    context.globalAlpha = 0.03;
    context.fill();
    context.fillStyle = shade;
    context.globalAlpha = 0.14;
    context.fill();
    context.globalAlpha = 0.3;
    context.lineWidth = 1;
    context.strokeStyle = color;
    context.stroke();

    // Latitude and longitude lines every 15°, front side only.
    context.globalAlpha = 0.12;
    context.beginPath();
    const line = (points: [number, number][]) => {
      let drawing = false;
      for (const [lat, lon] of points) {
        const p = project(lat, lon, rot, radius);
        if (p.depth <= 0) {
          drawing = false;
        } else if (drawing) {
          context.lineTo(cx + p.x, cy + p.y);
        } else {
          context.moveTo(cx + p.x, cy + p.y);
          drawing = true;
        }
      }
    };
    for (let lat = -75; lat <= 75; lat += 15) {
      const points: [number, number][] = [];
      for (let lon = -180; lon <= 180; lon += 3) {
        points.push([lat, lon]);
      }
      line(points);
    }
    for (let lon = -180; lon < 180; lon += 15) {
      const points: [number, number][] = [];
      for (let lat = -90; lat <= 90; lat += 3) {
        points.push([lat, lon]);
      }
      line(points);
    }
    context.stroke();

    // Dots fade toward the rim, so it reads as round.
    const dot = Math.max(radius * 0.0075, 0.9);
    const buckets: [number, number][][] = [[], [], []];
    for (const point of getLandPoints()) {
      const { x, y, depth } = project(point.lat, point.lon, rot, radius);
      if (depth <= 0) {
        continue;
      }
      buckets[depth < 0.35 ? 0 : depth < 0.7 ? 1 : 2].push([cx + x, cy + y]);
    }
    const alphas = [0.15, 0.3, 0.45];
    buckets.forEach((points, index) => {
      context.globalAlpha = alphas[index];
      context.beginPath();
      for (const [x, y] of points) {
        context.moveTo(x + dot, y);
        context.arc(x, y, dot, 0, Math.PI * 2);
      }
      context.fill();
    });
    context.globalAlpha = 1;
  }, [rot, size, radius, cx, cy]);

  function handlePointerDown(event: ReactPointerEvent<HTMLDivElement>) {
    if (event.button !== 0 || !event.isPrimary) {
      return;
    }
    // Grabbing a rolling globe stops it, like catching a ball.
    cancelAnimationFrame(spinFrameRef.current);
    setSpinning(false);
    movedRef.current = false;
    velocityRef.current = { lon: 0, lat: 0, time: performance.now() };
    dragRef.current = { x: event.clientX, y: event.clientY };
  }

  function handlePointerMove(event: ReactPointerEvent<HTMLDivElement>) {
    const drag = dragRef.current;
    if (!drag || radius <= 0) {
      return;
    }
    if (
      !movedRef.current &&
      Math.hypot(event.clientX - drag.x, event.clientY - drag.y) < 4
    ) {
      return;
    }
    event.currentTarget.setPointerCapture(event.pointerId);
    movedRef.current = true;
    setInteracted(true);
    setDragging(true);
    setDraggedSelection(selectedId);
    const perPixel = 57.3 / radius;
    const deltaLon = -(event.clientX - drag.x) * perPixel;
    const deltaLat = (event.clientY - drag.y) * perPixel;
    rotRef.current = {
      lon: rotRef.current.lon + deltaLon,
      lat: clamp(rotRef.current.lat + deltaLat, -60, 60),
    };
    // Smoothed speed in degrees per millisecond, for the throw.
    const now = performance.now();
    const elapsed = Math.max(now - velocityRef.current.time, 1);
    const previous = velocityRef.current;
    velocityRef.current = {
      lon: previous.lon * 0.3 + (deltaLon / elapsed) * 0.7,
      lat: previous.lat * 0.3 + (deltaLat / elapsed) * 0.7,
      time: now,
    };
    dragRef.current = { x: event.clientX, y: event.clientY };
    setRot(rotRef.current);
  }

  function handlePointerUp() {
    const wasDragging = dragRef.current && movedRef.current;
    dragRef.current = null;
    setDragging(false);
    const velocity = velocityRef.current;
    // Held still before letting go: no throw.
    if (
      !wasDragging ||
      reducedMotion ||
      performance.now() - velocity.time > 80
    ) {
      return;
    }
    let { lon: speedLon, lat: speedLat } = velocity;
    const max = 1.2;
    speedLon = clamp(speedLon, -max, max);
    speedLat = clamp(speedLat, -max, max);
    if (Math.hypot(speedLon, speedLat) < 0.01) {
      return;
    }
    setSpinning(true);
    let last = performance.now();
    function roll(now: number) {
      const step = Math.min(now - last, 32);
      last = now;
      // Friction: loses about 4% of its speed every 16 ms.
      const decay = 0.96 ** (step / 16);
      speedLon *= decay;
      speedLat *= decay;
      rotRef.current = {
        lon: rotRef.current.lon + speedLon * step,
        lat: clamp(rotRef.current.lat + speedLat * step, -60, 60),
      };
      setRot(rotRef.current);
      if (Math.hypot(speedLon, speedLat) > 0.002) {
        spinFrameRef.current = requestAnimationFrame(roll);
      } else {
        setSpinning(false);
      }
    }
    spinFrameRef.current = requestAnimationFrame(roll);
  }

  // Compare the position locally against the latest available regions.
  const selectClosest = useEffectEvent(({ coords }: GeolocationPosition) => {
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
  });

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

  const pins = regions.flatMap((region) => {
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
    return [{ region, x: cx + x, y: cy + y, depth }];
  });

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

      <div role="radiogroup" aria-label="Region on the globe">
        {pins.map(({ region, x, y, depth }) => {
          const isSelected = region.id === selectedId;
          const isHovered = region.id === hoveredId;
          const onFront = depth > 0.12;
          return (
            <div key={region.id}>
              {/* biome-ignore lint/a11y/useSemanticElements: custom radio option on the globe */}
              <button
                type="button"
                role="radio"
                aria-checked={isSelected}
                disabled={disabled || region.disabled}
                aria-label={`${region.city}, ${region.country}`}
                tabIndex={onFront ? 0 : -1}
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
                style={{ left: x, top: y, opacity: onFront ? 1 : 0 }}
                className={cn(
                  'group absolute flex h-6 w-6 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full transition-opacity',
                  'focus:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                  !onFront && 'pointer-events-none',
                  region.disabled
                    ? 'z-0 cursor-not-allowed'
                    : 'z-10 cursor-pointer',
                  isSelected && 'z-20',
                )}
              >
                {isSelected && (
                  <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-success opacity-30 motion-reduce:animate-none" />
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
                    !isSelected && isHovered && !region.disabled && 'scale-150',
                  )}
                />
              </button>
              {onFront && (isHovered || isSelected) && (
                <span
                  aria-hidden="true"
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
    </div>
  );
}
