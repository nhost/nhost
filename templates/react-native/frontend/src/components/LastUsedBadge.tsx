import { type StyleProp, StyleSheet, Text, type TextStyle } from 'react-native';
import { colors, fontSize } from '@/theme';

/** Marks the way the visitor last signed in on the sign-in list. */
export default function LastUsedBadge({
  style,
}: {
  style?: StyleProp<TextStyle>;
}) {
  return <Text style={[styles.badge, style]}>Last used</Text>;
}

const styles = StyleSheet.create({
  badge: {
    overflow: 'hidden',
    paddingHorizontal: 8,
    paddingVertical: 2,
    borderRadius: 999,
    backgroundColor: colors.primary,
    color: colors.primaryForeground,
    fontSize: fontSize.caption,
    fontWeight: '600',
  },
});
