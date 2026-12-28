import { type RefObject, useEffect, useRef } from 'react';
import { DEG, type GlobeSize, geometry, type Rotation } from './globeGeometry';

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

function drawStars(
  canvas: HTMLCanvasElement,
  size: GlobeSize,
  turn: Rotation,
  reducedMotion: boolean,
  now: number,
) {
  const context = canvas.getContext('2d');
  if (!context) {
    return;
  }
  const { cx, cy, radius } = geometry(size);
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
        ? 0.6 + 0.4 * Math.sin((now / star.twinkle) * Math.PI * 2 + star.phase)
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
export function useStars(
  size: GlobeSize,
  rotRef: RefObject<Rotation>,
  reducedMotion: boolean,
) {
  const starsRef = useRef<HTMLCanvasElement>(null);
  const { radius } = geometry(size);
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
      drawStars(canvas, size, turn, reducedMotion, now);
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
  }, [size, radius, rotRef, reducedMotion]);
  return starsRef;
}
