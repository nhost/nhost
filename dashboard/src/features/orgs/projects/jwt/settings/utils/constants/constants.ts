// UI will take first value as default SYMMETRIC_ALGORITHMS[0]
export const SYMMETRIC_ALGORITHMS = ['HS256', 'HS384', 'HS512'] as const;

export const ASYMMETRIC_ALGORITHMS = ['RS256', 'RS384', 'RS512'] as const;

// Five equal columns, until a narrow card would cut off the algorithm. Then the
// empty last column shrinks first.
export const KEY_FIELDS_GRID =
  'grid grid-cols-5 gap-4 lg:grid-cols-[minmax(8rem,1fr)_repeat(3,minmax(4rem,1fr))_minmax(0,1fr)]';
