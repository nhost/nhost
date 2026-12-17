export type Continent =
  | 'Americas'
  | 'Europe'
  | 'Asia Pacific'
  | 'Middle East & Africa';

export interface RegionLocation {
  lat: number;
  lon: number;
  continent: Continent;
  /** IANA time zone, for the UTC offset shown next to the city. */
  timeZone: string;
}

// Where each region's city sits, for the map pins and the dropdown groups.
// The backend only sends the city name, so new regions need a line here to get
// a pin; until then they still show in the list below the map.
const REGION_LOCATIONS: Record<string, RegionLocation> = {
  aragon: {
    lat: 41.6,
    lon: -0.9,
    continent: 'Europe',
    timeZone: 'Europe/Madrid',
  },
  aragón: {
    lat: 41.6,
    lon: -0.9,
    continent: 'Europe',
    timeZone: 'Europe/Madrid',
  },
  frankfurt: {
    lat: 50.1,
    lon: 8.7,
    continent: 'Europe',
    timeZone: 'Europe/Berlin',
  },
  london: {
    lat: 51.5,
    lon: -0.1,
    continent: 'Europe',
    timeZone: 'Europe/London',
  },
  montreal: {
    lat: 45.5,
    lon: -73.6,
    continent: 'Americas',
    timeZone: 'America/Toronto',
  },
  montréal: {
    lat: 45.5,
    lon: -73.6,
    continent: 'Americas',
    timeZone: 'America/Toronto',
  },
  mumbai: {
    lat: 19.1,
    lon: 72.9,
    continent: 'Asia Pacific',
    timeZone: 'Asia/Kolkata',
  },
  'n. virginia': {
    lat: 38.9,
    lon: -77.4,
    continent: 'Americas',
    timeZone: 'America/New_York',
  },
  'north virginia': {
    lat: 38.9,
    lon: -77.4,
    continent: 'Americas',
    timeZone: 'America/New_York',
  },
  oregon: {
    lat: 45.8,
    lon: -119.7,
    continent: 'Americas',
    timeZone: 'America/Los_Angeles',
  },
  'são paulo': {
    lat: -23.5,
    lon: -46.6,
    continent: 'Americas',
    timeZone: 'America/Sao_Paulo',
  },
  'sao paulo': {
    lat: -23.5,
    lon: -46.6,
    continent: 'Americas',
    timeZone: 'America/Sao_Paulo',
  },
  singapore: {
    lat: 1.35,
    lon: 103.8,
    continent: 'Asia Pacific',
    timeZone: 'Asia/Singapore',
  },
  stockholm: {
    lat: 59.3,
    lon: 18.1,
    continent: 'Europe',
    timeZone: 'Europe/Stockholm',
  },
  sydney: {
    lat: -33.9,
    lon: 151.2,
    continent: 'Asia Pacific',
    timeZone: 'Australia/Sydney',
  },
};

export function getRegionLocation(city: string): RegionLocation | undefined {
  return REGION_LOCATIONS[city.trim().toLowerCase()];
}

/** "UTC+1", "UTC+5:30", "UTC" for a time zone, right now (follows DST). */
export function getUtcOffset(timeZone: string) {
  const offset = new Intl.DateTimeFormat('en-US', {
    timeZone,
    timeZoneName: 'shortOffset',
  })
    .formatToParts(new Date())
    .find((part) => part.type === 'timeZoneName')?.value;
  return offset ? offset.replace('GMT', 'UTC') : '';
}
