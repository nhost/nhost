import { StyleSheet, Text } from 'react-native';
import { SettingsItem, SettingsSection } from '@/components/Setting';
import { useLoad } from '@/lib/useLoad';
import { listSessions } from '@/screens/account/actions';
import SessionList from '@/screens/account/SessionList';
import { sortSessions } from '@/screens/account/sessions';
import { colors, fontSize, inset, minTouch } from '@/theme';

/** The account's sessions, each with a way to end it. */
export default function SessionsCard() {
  const loaded = useLoad(listSessions);

  return (
    <SettingsSection title="Sessions">
      {!loaded ? (
        <SettingsItem style={styles.item}>
          <Text style={styles.loading}>Loading…</Text>
        </SettingsItem>
      ) : loaded.error ? (
        <SettingsItem style={styles.item}>
          <Text role="alert" style={styles.error}>
            {loaded.error}
          </Text>
        </SettingsItem>
      ) : (
        <SessionList sessions={sortSessions(loaded.sessions ?? [])} />
      )}
    </SettingsSection>
  );
}

const styles = StyleSheet.create({
  item: {
    justifyContent: 'center',
    minHeight: minTouch + 8,
    paddingHorizontal: inset.card,
    paddingVertical: 12,
  },
  loading: {
    color: colors.mutedForeground,
    fontSize: fontSize.subhead,
  },
  error: {
    color: colors.destructive,
    fontSize: fontSize.subhead,
  },
});
