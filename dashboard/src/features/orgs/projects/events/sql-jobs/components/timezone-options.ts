function utcOffset(zone: string) {
  const name =
    new Intl.DateTimeFormat('en-US', {
      timeZone: zone,
      timeZoneName: 'shortOffset',
    })
      .formatToParts(new Date())
      .find(({ type }) => type === 'timeZoneName')?.value ?? 'GMT';
  const match = name.match(/GMT([+-])(\d+)(?::(\d+))?/);
  if (!match) {
    return { label: 'UTC+0', minutes: 0 };
  }
  const [, sign, hours, minutes = '00'] = match;
  const total =
    (Number(hours) * 60 + Number(minutes)) * (sign === '-' ? -1 : 1);
  const label = `UTC${sign}${Number(hours)}${minutes === '00' ? '' : `:${minutes}`}`;
  return { label, minutes: total };
}

export function timezoneOptions(current: string) {
  const zones = new Set(['UTC', 'GMT', ...Intl.supportedValuesOf('timeZone')]);
  zones.add(current);
  return [...zones]
    .map((zone) => {
      const offset = utcOffset(zone);
      return {
        value: zone,
        label: `${zone.replaceAll('_', ' ')} (${offset.label})`,
        keywords: [zone, offset.label],
        minutes: offset.minutes,
      };
    })
    .sort((a, b) => a.minutes - b.minutes || a.value.localeCompare(b.value))
    .map(({ minutes: _minutes, ...option }) => option);
}
