import type { ReactNode } from 'react';
import {
  Pressable,
  type PressableProps,
  type StyleProp,
  StyleSheet,
  type ViewStyle,
} from 'react-native';
import { colors, inset, minTouch } from '@/theme';

/**
 * A row of a grouped list that opens something. Its own component, so a
 * `Link` can wrap it with `asChild` and still leave it its pressed state.
 */
export default function ListRow({
  style,
  children,
  ...props
}: Omit<PressableProps, 'children' | 'style'> & {
  style?: StyleProp<ViewStyle>;
  children: ReactNode;
}) {
  return (
    <Pressable
      style={({ pressed }) => [styles.row, pressed && styles.pressed, style]}
      {...props}
    >
      {children}
    </Pressable>
  );
}

const styles = StyleSheet.create({
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    minHeight: minTouch + 8,
    paddingHorizontal: inset.card,
    paddingVertical: 12,
  },
  pressed: {
    backgroundColor: colors.accent,
  },
});
