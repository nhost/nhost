import { useWindowDimensions } from 'react-native';

// React Native's text scale is 1.35 at iOS's largest standard size and 1.79 at
// its first accessibility size; Android's font size setting goes up to 2.
const LARGE_TEXT_SCALE = 1.7;

/**
 * Whether the text is at an accessibility size, where a row has no room for
 * its parts side by side and lays them out one under another, as iOS's
 * Settings app does.
 */
export function useLargeText(): boolean {
  return useWindowDimensions().fontScale >= LARGE_TEXT_SCALE;
}
