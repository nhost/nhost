import {
  type PointerEvent as ReactPointerEvent,
  useEffect,
  useRef,
  useState,
} from 'react';
import { clamp, type Rotation } from './globeGeometry';
import { getRegionLocation } from './regionLocations';
import type { RegionSelectorProps } from './types';

function useMotionState() {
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
  const [reducedMotion, setReducedMotion] = useState(true);
  useEffect(() => {
    const query = window.matchMedia('(prefers-reduced-motion: reduce)');
    const sync = () => setReducedMotion(query.matches);
    sync();
    query.addEventListener('change', sync);
    return () => query.removeEventListener('change', sync);
  }, []);
  useEffect(() => () => cancelAnimationFrame(spinFrameRef.current), []);
  return {
    rotRef,
    rot,
    setRot,
    dragRef,
    movedRef,
    draggedSelection,
    setDraggedSelection,
    interacted,
    setInteracted,
    dragging,
    setDragging,
    velocityRef,
    spinFrameRef,
    spinning,
    setSpinning,
    pinHoverId,
    setPinHoverId,
    reducedMotion,
  };
}
type Motion = ReturnType<typeof useMotionState>;
function getTarget(
  { regions, hoveredId, selectedId }: RegionSelectorProps,
  pinHoverId: string | null,
) {
  const selected = regions.find((region) => region.id === selectedId);
  const listHovered =
    hoveredId && hoveredId !== pinHoverId
      ? regions.find((region) => region.id === hoveredId)
      : undefined;
  const hoverLocation = listHovered && getRegionLocation(listHovered.city);
  const selectedLocation = selected && getRegionLocation(selected.city);
  // Hovering a card in the list turns the globe to it; otherwise the pick.
  const location = hoverLocation || selectedLocation;
  return { location, hoverLocation };
}
function useTurn(props: RegionSelectorProps, radius: number, motion: Motion) {
  const {
    pinHoverId,
    setDraggedSelection,
    dragging,
    spinning,
    draggedSelection,
    interacted,
    reducedMotion,
    spinFrameRef,
    setSpinning,
    rotRef,
    setRot,
  } = motion;
  const { selectedId } = props;
  const { location, hoverLocation } = getTarget(props, pinHoverId);
  useEffect(() => {
    setDraggedSelection((previous) =>
      previous === selectedId ? previous : null,
    );
  }, [selectedId, setDraggedSelection]);

  useEffect(() => {
    if (
      radius <= 0 ||
      dragging ||
      (!hoverLocation && (spinning || draggedSelection === selectedId)) ||
      (!location && (selectedId || interacted || reducedMotion))
    ) {
      return undefined;
    }
    // Hovering a card stops a roll and turns to that card's city.
    cancelAnimationFrame(spinFrameRef.current);
    setSpinning(false);
    return animateTurn(
      rotRef.current,
      (next) => {
        rotRef.current = next;
        setRot(next);
      },
      location,
      reducedMotion,
    );
  }, [
    radius,
    spinFrameRef,
    rotRef,
    setRot,
    setSpinning,
    location,
    hoverLocation,
    selectedId,
    reducedMotion,
    interacted,
    dragging,
    spinning,
    draggedSelection,
  ]);
}
function animateTurn(
  from: Rotation,
  update: (next: Rotation) => void,
  location: Rotation | undefined,
  reducedMotion: boolean,
) {
  const start = performance.now();
  const diff = location
    ? ((((location.lon - from.lon) % 360) + 540) % 360) - 180
    : 0;
  let frame = 0;
  function tick(now: number) {
    const elapsed = now - start;
    const progress = reducedMotion ? 1 : clamp(elapsed / 900, 0, 1);
    const eased = 1 - (1 - progress) ** 3;
    const next = location
      ? {
          lon: from.lon + diff * eased,
          lat:
            from.lat + (clamp(location.lat * 0.75, -30, 45) - from.lat) * eased,
        }
      : { ...from, lon: from.lon - elapsed * 0.0048 };
    update(next);
    if (!location || progress < 1) {
      frame = requestAnimationFrame(tick);
    }
  }
  frame = requestAnimationFrame(tick);
  return () => cancelAnimationFrame(frame);
}
function moveGlobe(
  event: ReactPointerEvent<HTMLDivElement>,
  motion: Motion,
  selectedId: string,
  radius: number,
) {
  const {
    dragRef,
    movedRef,
    setInteracted,
    setDragging,
    setDraggedSelection,
    rotRef,
    velocityRef,
    setRot,
  } = motion;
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
function releaseGlobe(motion: Motion) {
  const {
    dragRef,
    movedRef,
    setDragging,
    velocityRef,
    reducedMotion,
    setSpinning,
    rotRef,
    setRot,
    spinFrameRef,
  } = motion;
  const wasDragging = dragRef.current && movedRef.current;
  dragRef.current = null;
  setDragging(false);
  const velocity = velocityRef.current;
  // Held still before letting go: no throw.
  if (!wasDragging || reducedMotion || performance.now() - velocity.time > 80) {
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
export function useGlobeMotion(props: RegionSelectorProps, radius: number) {
  const motion = useMotionState();
  useTurn(props, radius, motion);
  const { spinFrameRef, setSpinning, movedRef, velocityRef, dragRef } = motion;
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
  return {
    ...motion,
    handlePointerDown,
    handlePointerMove: (event: ReactPointerEvent<HTMLDivElement>) =>
      moveGlobe(event, motion, props.selectedId, radius),
    handlePointerUp: () => releaseGlobe(motion),
  };
}
