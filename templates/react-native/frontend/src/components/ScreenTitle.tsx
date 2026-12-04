import type { ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { colors, fontSize, maxFontScale } from '@/theme';

/**
 * A screen's title, large at the top of its content rather than in the
 * header, which keeps to the way back and the account.
 */
export default function ScreenTitle({
  title,
  description,
}: {
  title: string;
  description?: ReactNode;
}) {
  return (
    <View style={styles.header}>
      <Text
        role="heading"
        maxFontSizeMultiplier={maxFontScale.title}
        style={styles.title}
      >
        {title}
      </Text>
      {description ? (
        <Text style={styles.description}>{description}</Text>
      ) : null}
    </View>
  );
}

const styles = StyleSheet.create({
  header: {
    gap: 8,
    marginBottom: 28,
  },
  title: {
    color: colors.foreground,
    fontSize: fontSize.title,
    fontWeight: '700',
    letterSpacing: 0.2,
  },
  description: {
    color: colors.mutedForeground,
    fontSize: fontSize.body,
    lineHeight: 23,
  },
});
