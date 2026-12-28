import { Platform } from 'react-native';

// One palette, dark, no theme to switch to: the React starter's tokens, from
// its oklch values to sRGB.
export const colors = {
  background: '#1d1d1d',
  foreground: '#f5f5f5',
  card: '#262626',
  primary: '#e4e4e4',
  primaryForeground: '#1d1d1d',
  secondary: '#333333',
  muted: '#333333',
  mutedForeground: '#a4a4a4',
  accent: '#333333',
  destructive: '#ff6467',
  destructiveBackground: 'rgba(255, 100, 103, 0.1)',
  destructiveBorder: 'rgba(255, 100, 103, 0.5)',
  success: '#3ecf8e',
  border: 'rgba(255, 255, 255, 0.12)',
  input: 'rgba(255, 255, 255, 0.18)',
  ring: '#808080',
} as const;

export const radius = {
  md: 8,
  lg: 12,
  xl: 20,
} as const;

// Horizontal space on a phone's width: from the screen's edge to its content,
// and from a grouped list's edge to its rows.
export const inset = {
  screen: 20,
  card: 16,
} as const;

// Apple's text styles, which Android's type scale is close to. Body is each
// platform's reading size: 17 points on iOS, 16 on Android.
export const fontSize = {
  caption: 12,
  footnote: 13,
  subhead: 15,
  body: Platform.select({ ios: 17, default: 16 }),
  title3: 20,
  title: 28,
} as const;

// React Native grows every size by one factor, up to 3.6 times at iOS's
// largest text size, while Apple's styles grow less the larger they start.
// Titles stop near Apple's largest: 58 points for Title 1, 55 for Title 3.
export const maxFontScale = {
  title: 2,
  title3: 2.75,
} as const;

// The least a control is tall: Apple asks for 44 points, Android for 48.
export const minTouch = Platform.select({ ios: 44, default: 48 });

export const monospace = Platform.select({
  ios: 'Menlo',
  default: 'monospace',
});
