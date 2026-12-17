import type { User } from '@nhost/nhost-js/auth';
import { StyleSheet, Text, View } from 'react-native';
import UserAvatar from '@/components/UserAvatar';
import AvatarForm from '@/screens/account/AvatarForm';
import CopyUserId from '@/screens/account/CopyUserId';
import DisplayNameField from '@/screens/account/DisplayNameField';
import { colors, fontSize } from '@/theme';

// A fixed zone rather than the device's: the day it says has to be the one the
// auth service stored.
const joined = new Intl.DateTimeFormat('en-US', {
  dateStyle: 'medium',
  timeZone: 'UTC',
});

/** The top of the account screen: who this is, centred under the avatar. */
export default function ProfileSummary({ user }: { user: User }) {
  return (
    <View style={styles.profile}>
      {/* Nothing to take down when the account has no avatar at all. */}
      <AvatarForm canRemove={Boolean(user.avatarUrl)}>
        <UserAvatar
          avatarUrl={user.avatarUrl}
          displayName={user.displayName}
          width={192}
          size={96}
        />
      </AvatarForm>

      {/* The id, role and locale are what a developer reads and the account's
          owner mostly does not, so they are small. */}
      <View style={styles.details}>
        <DisplayNameField displayName={user.displayName} />
        <CopyUserId id={user.id} />
        <Text style={styles.meta}>
          Joined {joined.format(new Date(user.createdAt))}
        </Text>
        {/* The default role on its own: `user.roles` always carries `me` as
            well, which says nothing here. */}
        <Text style={styles.meta}>
          Role <Text style={styles.value}>{user.defaultRole}</Text> · Locale{' '}
          <Text style={styles.value}>{user.locale}</Text>
        </Text>
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  profile: {
    alignItems: 'center',
    gap: 16,
  },
  details: {
    alignSelf: 'stretch',
    alignItems: 'center',
    gap: 8,
  },
  meta: {
    color: colors.mutedForeground,
    fontSize: fontSize.footnote,
    textAlign: 'center',
  },
  value: {
    fontWeight: '600',
  },
});
