import { Link } from 'expo-router';
import { StyleSheet, Text, View } from 'react-native';
import { colors, fontSize } from '@/theme';

/** The link to the docs, at the foot of the home screen. */
export default function Footer() {
  return (
    <View style={styles.footer}>
      <Link href="https://docs.nhost.io" asChild>
        <Text role="link" aria-label="Docs" style={styles.link}>
          Docs ↗
        </Text>
      </Link>
    </View>
  );
}

const styles = StyleSheet.create({
  footer: {
    alignItems: 'center',
  },
  link: {
    paddingHorizontal: 16,
    paddingVertical: 12,
    color: colors.mutedForeground,
    fontSize: fontSize.subhead,
    fontWeight: '500',
  },
});
