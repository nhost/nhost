import createRateLimiter from './createRateLimiter';

describe('createRateLimiter', () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('rejects hits over the limit until the window ends', () => {
    const isAllowed = createRateLimiter({ limit: 2, windowMs: 1000 });

    expect(isAllowed('a')).toBe(true);
    vi.advanceTimersByTime(600);
    expect(isAllowed('a')).toBe(true);
    expect(isAllowed('a')).toBe(false);

    vi.advanceTimersByTime(399);
    expect(isAllowed('a')).toBe(false);

    vi.advanceTimersByTime(1);
    expect(isAllowed('a')).toBe(true);
  });

  it('counts each key separately', () => {
    const isAllowed = createRateLimiter({ limit: 1, windowMs: 1000 });

    expect(isAllowed('a')).toBe(true);
    expect(isAllowed('a')).toBe(false);
    expect(isAllowed('b')).toBe(true);
  });
});
