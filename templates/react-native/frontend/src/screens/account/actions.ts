import { File } from 'expo-file-system';
import { INVALID_EMAIL, looksLikeEmail } from '@/lib/email';
import { signOut } from '@/lib/nhost/actions';
import {
  getVerifiedUser,
  nhost,
  updateSessionUser,
  type VerifiedUser,
} from '@/lib/nhost/client';
import {
  type ActionResult,
  AUTH_UNAVAILABLE,
  errorMessage,
  RETRY_IN,
  SIGNED_OUT,
} from '@/lib/nhost/errors';
import { graphqlErrorMessage } from '@/lib/nhost/graphql';
import { startFlow } from '@/lib/nhost/links';
import {
  AVATAR_NOT_AN_IMAGE,
  AVATAR_TOO_LARGE,
  type AvatarFile,
  avatarFileIdFrom,
  avatarUrlFor,
  isAvatarType,
  MAX_AVATAR_BYTES,
} from '@/screens/account/avatar';

// Where the links in the emails below land. Fixed rather than taken from the
// caller, so nothing here can aim a link at another screen.
const ACCOUNT_PATH = '/account';

// An auth service that could not answer says nothing about the session.
const unverified = ({
  reason,
}: Extract<VerifiedUser, { user: null }>): string =>
  reason === 'unavailable' ? AUTH_UNAVAILABLE : SIGNED_OUT;

// Sends a confirmation link to the new address. The change happens when that
// link is opened, not here: until then the old address is the account's.
export async function changeEmail(newEmail: string): Promise<ActionResult> {
  const address = newEmail.trim();
  if (!address) {
    return { error: 'A new email address is required.' };
  }
  if (!looksLikeEmail(address)) {
    return { error: INVALID_EMAIL };
  }

  try {
    if (!nhost.getUserSession()) {
      return { error: SIGNED_OUT };
    }

    const { codeChallenge, redirectTo } = await startFlow(
      'emailChange',
      ACCOUNT_PATH,
    );
    await nhost.auth.changeUserEmail({
      newEmail: address,
      options: { redirectTo },
      codeChallenge,
    });

    return { success: true };
  } catch (err) {
    return {
      error: `Could not start the email change: ${errorMessage(err, RETRY_IN.email)}`,
    };
  }
}

// The auth API has no write endpoint for a profile field, so this goes through
// GraphQL and the update permission in nhost/metadata.
export async function updateDisplayName(
  displayName: string,
): Promise<ActionResult> {
  const trimmed = displayName.trim();
  if (!trimmed) {
    return { error: 'A display name is required.' };
  }

  try {
    const id = nhost.getUserSession()?.user?.id;

    if (!id) {
      return { error: SIGNED_OUT };
    }

    const { body } = await nhost.graphql.request<{
      updateUser: { id: string } | null;
    }>({
      query: `mutation UpdateDisplayName($id: uuid!, $displayName: String!) {
        updateUser(pk_columns: { id: $id }, _set: { displayName: $displayName }) {
          id
        }
      }`,
      variables: { id, displayName: trimmed },
    });

    if (body.errors?.length) {
      return { error: graphqlErrorMessage(body.errors) };
    }

    if (!body.data?.updateUser) {
      return { error: 'The backend did not update this account.' };
    }

    updateSessionUser({ displayName: trimmed });

    return { success: true };
  } catch (err) {
    return { error: `Could not save the display name: ${errorMessage(err)}` };
  }
}

// Returns why the account's avatar could not be set to `avatarUrl`, or
// undefined once it is.
async function setAvatarUrl(
  userId: string,
  avatarUrl: string,
): Promise<string | undefined> {
  try {
    const { body } = await nhost.graphql.request<{
      updateUser: { id: string } | null;
    }>({
      query: `mutation UpdateAvatar($id: uuid!, $avatarUrl: String!) {
        updateUser(pk_columns: { id: $id }, _set: { avatarUrl: $avatarUrl }) {
          id
        }
      }`,
      variables: { id: userId, avatarUrl },
    });

    if (body.errors?.length) {
      return graphqlErrorMessage(body.errors);
    }

    if (!body.data?.updateUser) {
      return 'The backend did not update this account.';
    }

    return undefined;
  } catch (err) {
    return `Could not update the avatar: ${errorMessage(err)}`;
  }
}

// The file goes to storage, the account's avatar_url is pointed at it, and the
// file the previous avatar named is deleted.
export async function uploadAvatar(file: AvatarFile): Promise<ActionResult> {
  if (!file.uri || file.size === 0) {
    return { error: 'Choose an image first.' };
  }

  if (!isAvatarType(file.type)) {
    return { error: AVATAR_NOT_AN_IMAGE };
  }

  if (file.size > MAX_AVATAR_BYTES) {
    return { error: AVATAR_TOO_LARGE };
  }

  try {
    const verified = await getVerifiedUser();

    if (!verified.user) {
      return { error: unverified(verified) };
    }

    const { user } = verified;

    const { body: uploaded } = await nhost.storage.uploadFiles({
      'bucket-id': 'default',
      // Expo's fetch sends a file part only for a Blob or something with
      // `bytes()`, such as this, and not React Native's `{ uri }` objects.
      // Storage reads the type from the bytes, not from the part.
      'file[]': [new File(file.uri)],
    });
    const fileId = uploaded.processedFiles[0]?.id;

    if (!fileId) {
      return { error: 'The storage service did not keep the file.' };
    }

    const failure = await setAvatarUrl(user.id, avatarUrlFor(fileId));

    if (failure) {
      // Nothing should refer to the new file, and only this request knows
      // its id.
      await nhost.storage.deleteFile(fileId).catch((err: unknown) => {
        console.error('Could not delete the unused avatar:', err);
      });
      return { error: failure };
    }

    updateSessionUser({ avatarUrl: avatarUrlFor(fileId) });

    const previous = avatarFileIdFrom(user.avatarUrl);
    if (previous && previous !== fileId) {
      // The new avatar is already in place; a leftover file is worth a log
      // line, not a failure the user has to act on.
      await nhost.storage.deleteFile(previous).catch((err: unknown) => {
        console.error('Could not delete the previous avatar:', err);
      });
    }

    return { success: true };
  } catch (err) {
    return { error: `Could not upload the avatar: ${errorMessage(err)}` };
  }
}

// The account stops pointing at an avatar first, then the file goes.
export async function removeAvatar(): Promise<ActionResult> {
  try {
    const verified = await getVerifiedUser();

    if (!verified.user) {
      return { error: unverified(verified) };
    }

    const { user } = verified;

    if (!user.avatarUrl) {
      return { error: 'There is no avatar to remove.' };
    }

    const failure = await setAvatarUrl(user.id, '');

    if (failure) {
      return { error: failure };
    }

    updateSessionUser({ avatarUrl: '' });

    const fileId = avatarFileIdFrom(user.avatarUrl);
    if (fileId) {
      // The account already shows no avatar; a leftover file is worth a log
      // line, not a failure the user has to act on.
      await nhost.storage.deleteFile(fileId).catch((err: unknown) => {
        console.error('Could not delete the removed avatar:', err);
      });
    }

    return { success: true };
  } catch (err) {
    return { error: `Could not remove the avatar: ${errorMessage(err)}` };
  }
}

// Closing the account for good. The avatar goes first: deleting the row
// leaves a storage file behind, and no session to delete it with.
export async function deleteAccount(): Promise<ActionResult> {
  try {
    const verified = await getVerifiedUser();

    if (!verified.user) {
      return { error: unverified(verified) };
    }

    const { user } = verified;

    const fileId = avatarFileIdFrom(user.avatarUrl);

    if (fileId) {
      await nhost.storage.deleteFile(fileId).catch((err: unknown) => {
        console.error('Could not delete the avatar of a closing account:', err);
      });
    }

    const { body } = await nhost.graphql.request<{
      deleteUser: { id: string } | null;
    }>({
      query: `mutation DeleteAccount($id: uuid!) {
        deleteUser(id: $id) {
          id
        }
      }`,
      variables: { id: user.id },
    });

    if (body.errors?.length) {
      return { error: graphqlErrorMessage(body.errors) };
    }

    if (!body.data?.deleteUser) {
      return { error: 'The backend did not delete this account.' };
    }

    await signOut();

    return { success: true };
  } catch (err) {
    return { error: `Could not delete the account: ${errorMessage(err)}` };
  }
}

// For an address that was never verified: sign-up sent one link, this sends
// another.
export async function resendVerification(): Promise<ActionResult> {
  try {
    const verified = await getVerifiedUser();

    if (!verified.user) {
      return { error: unverified(verified) };
    }

    const { email } = verified.user;

    if (!email) {
      return { error: SIGNED_OUT };
    }

    const { codeChallenge, redirectTo } = await startFlow(
      'emailVerify',
      ACCOUNT_PATH,
    );
    await nhost.auth.sendVerificationEmail({
      email,
      options: { redirectTo },
      codeChallenge,
    });

    return { success: true };
  } catch (err) {
    return {
      error: `Could not send the verification email: ${errorMessage(err, RETRY_IN.email)}`,
    };
  }
}

export type AccountSession = {
  id: string;
  createdAt: string;
  current: boolean;
};

// Every device signed in to the account, from the refresh tokens' rows and the
// permission on them in nhost/metadata.
export async function listSessions(): Promise<
  ActionResult & { sessions?: AccountSession[] }
> {
  try {
    const session = nhost.getUserSession();

    if (!session) {
      return { error: SIGNED_OUT };
    }

    const { body } = await nhost.graphql.request<{
      authRefreshTokens: Omit<AccountSession, 'current'>[];
    }>({
      query: `query Sessions {
        authRefreshTokens(
          where: { expiresAt: { _gt: "now()" } }
          order_by: { createdAt: desc }
        ) { id createdAt }
      }`,
    });

    if (body.errors?.length) {
      return { error: graphqlErrorMessage(body.errors) };
    }

    return {
      sessions: (body.data?.authRefreshTokens ?? []).map((row) => ({
        ...row,
        current: row.id === session.refreshTokenId,
      })),
    };
  } catch (err) {
    return { error: `Could not list the sessions: ${errorMessage(err)}` };
  }
}

// Revokes one other session. Not this one: the nav signs this device out
// properly, stored session included.
export async function signOutSession(id: string): Promise<ActionResult> {
  if (!id) {
    return { error: 'Which session?' };
  }

  try {
    const session = nhost.getUserSession();

    if (!session) {
      return { error: SIGNED_OUT };
    }

    if (id === session.refreshTokenId) {
      return {
        error:
          'This is the session you are using. Sign out from the menu instead.',
      };
    }

    const { body } = await nhost.graphql.request<{
      deleteAuthRefreshToken: { id: string } | null;
    }>({
      query: `mutation SignOutSession($id: uuid!) {
        deleteAuthRefreshToken(id: $id) { id }
      }`,
      variables: { id },
    });

    if (body.errors?.length) {
      return { error: graphqlErrorMessage(body.errors) };
    }

    if (!body.data?.deleteAuthRefreshToken) {
      return { error: 'That session is not on this account.' };
    }

    return { success: true };
  } catch (err) {
    return { error: `Could not sign out the session: ${errorMessage(err)}` };
  }
}
