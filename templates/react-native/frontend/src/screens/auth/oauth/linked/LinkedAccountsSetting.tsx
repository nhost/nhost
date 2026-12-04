import type { User } from '@nhost/nhost-js/auth';
import { StyleSheet, Text } from 'react-native';
import { DialogSetting } from '@/components/Setting';
import { useLoad } from '@/lib/useLoad';
import { listLinkedAccounts } from '@/screens/auth/oauth/linked/actions';
import ManageLinkedAccounts, {
  type LinkedProvider,
} from '@/screens/auth/oauth/linked/ManageLinkedAccounts';
import { configuredProviders } from '@/screens/auth/oauth/providers';
import { colors, fontSize } from '@/theme';

// Fixed locale and zone, as on the profile.
const day = new Intl.DateTimeFormat('en-US', {
  dateStyle: 'medium',
  timeZone: 'UTC',
});

/**
 * The providers the deployment set up, and which of them this account can sign
 * in with.
 */
export default function LinkedAccountsSetting({ user }: { user: User }) {
  const loaded = useLoad(listLinkedAccounts);
  const all = loaded?.links ?? [];

  const providers: LinkedProvider[] = configuredProviders().map(
    ({ id, name }) => {
      const link = all.find(({ providerId }) => providerId === id);
      return {
        id,
        name,
        link: link
          ? { id: link.id, since: day.format(new Date(link.createdAt)) }
          : undefined,
      };
    },
  );
  const linked = providers.filter(({ link }) => link);

  let value: string;
  if (!loaded) {
    value = 'Loading…';
  } else if (loaded.error) {
    value = 'Could not load';
  } else if (linked.length === 0) {
    value = 'None';
  } else {
    value = linked.map(({ name }) => name).join(', ');
  }

  return (
    <DialogSetting
      label="Linked accounts"
      value={value}
      action={loaded && !loaded.error && linked.length === 0 ? 'Add' : 'Manage'}
      title="Linked accounts"
      description="Sign in to this account with any of these as well."
    >
      {!loaded ? (
        <Text style={styles.muted}>Loading…</Text>
      ) : loaded.error ? (
        <Text role="alert" style={styles.error}>
          {loaded.error}
        </Text>
      ) : (
        <ManageLinkedAccounts
          providers={providers}
          email={user.email}
          links={all.length}
        />
      )}
    </DialogSetting>
  );
}

const styles = StyleSheet.create({
  muted: {
    color: colors.mutedForeground,
    fontSize: fontSize.subhead,
  },
  error: {
    color: colors.destructive,
    fontSize: fontSize.subhead,
  },
});
