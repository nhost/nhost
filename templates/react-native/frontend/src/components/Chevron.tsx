import Svg, { Path } from 'react-native-svg';
import { colors } from '@/theme';

/** The mark at the end of a row that opens something. */
export default function Chevron() {
  return (
    <Svg
      aria-hidden
      width={16}
      height={16}
      viewBox="0 0 24 24"
      fill="none"
      stroke={colors.mutedForeground}
      strokeWidth={2.5}
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <Path d="m9 18 6-6-6-6" />
    </Svg>
  );
}
