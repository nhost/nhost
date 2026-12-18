export interface Rotation {
  lon: number;
  lat: number;
}

export const DEG = Math.PI / 180;

/** Orthographic projection: x, y from the globe center, depth 1 = facing you. */
export function project(
  lat: number,
  lon: number,
  rot: Rotation,
  radius: number,
) {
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

/** Angle between two places on the globe, in radians. */
export function distanceBetween(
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

export function clamp(value: number, min: number, max: number) {
  return Math.min(Math.max(value, min), max);
}

export interface GlobeSize {
  width: number;
  height: number;
}
export function geometry(size: GlobeSize) {
  // Room on the left and right so the globe doesn't touch the card's edges.
  const radius = Math.min(size.width * 0.37, size.height * 0.42);
  const cx = size.width / 2;
  const cy = size.height / 2;
  return { radius, cx, cy };
}
