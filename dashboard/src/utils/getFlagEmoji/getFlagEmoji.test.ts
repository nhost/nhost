import getFlagEmoji from './getFlagEmoji';

it.each([
  ['DE', '🇩🇪'],
  ['de', '🇩🇪'],
  ['US', '🇺🇸'],
])('converts %s to the %s flag', (code, flag) => {
  expect(getFlagEmoji(code)).toBe(flag);
});
