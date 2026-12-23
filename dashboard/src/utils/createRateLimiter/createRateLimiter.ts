interface RateLimiterOptions {
  limit: number;
  windowMs: number;
}

interface RateLimitWindow {
  count: number;
  expiresAt: number;
}

/**
 * Creates a fixed-window rate limiter that keeps its counters in memory, so
 * each server instance enforces the limit on its own.
 *
 * @returns A function that counts a hit for a key and returns whether the key
 * is still within the limit.
 */
export default function createRateLimiter({
  limit,
  windowMs,
}: RateLimiterOptions) {
  const windows = new Map<string, RateLimitWindow>();

  return function isAllowed(key: string): boolean {
    const now = Date.now();

    for (const [storedKey, { expiresAt }] of windows) {
      if (expiresAt <= now) {
        windows.delete(storedKey);
      }
    }

    const current = windows.get(key) ?? { count: 0, expiresAt: now + windowMs };

    if (current.count >= limit) {
      return false;
    }

    windows.set(key, { ...current, count: current.count + 1 });

    return true;
  };
}
