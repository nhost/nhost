import { useLayoutEffect, useRef } from 'react';
import {
  type GlobeSize,
  geometry,
  project,
  type Rotation,
} from './globeGeometry';
import { LAND_MASK } from './landMask';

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

interface Drawing {
  context: CanvasRenderingContext2D;
  cx: number;
  cy: number;
  radius: number;
  rot: Rotation;
}
function drawSphere(
  { context, cx, cy, radius }: Drawing,
  color: string,
  primary: string,
) {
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
}
function drawGrid({ context, cx, cy, radius, rot }: Drawing) {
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
}
function drawLand({ context, cx, cy, radius, rot }: Drawing, color: string) {
  context.fillStyle = color;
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
}
export function useGlobeCanvas(size: GlobeSize, rot: Rotation) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const { radius, cx, cy } = geometry(size);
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

    const drawing = { context, cx, cy, radius, rot };
    drawSphere(drawing, color, primary);
    drawGrid(drawing);
    drawLand(drawing, color);
  }, [rot, size, radius, cx, cy]);
  return canvasRef;
}
