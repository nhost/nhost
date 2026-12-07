import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { appOrigin } from '#lib/nhost/env.server.ts';
import { handlerOf } from '#lib/testing/appServer.ts';
import {
  changeEmail,
  deleteAccount,
  listSessions,
  removeAvatar,
  signOutSession,
  updateDisplayName,
  uploadAvatar as uploadAvatarForm,
} from './actions.remote.ts';

const uploadAvatar = handlerOf(uploadAvatarForm);

const client = vi.hoisted(() => ({
  session: null as {
    refreshTokenId?: string;
    user?: { id: string };
  } | null,
  verifiedUser: null as {
    id: string;
    email?: string;
    avatarUrl?: string;
  } | null,
  auth: {
    changeUserEmail: vi.fn(),
    sendVerificationEmail: vi.fn(),
  },
  graphql: { request: vi.fn() },
  storage: { uploadFiles: vi.fn(), deleteFile: vi.fn() },
}));

const updateSessionUser = vi.hoisted(() => vi.fn());

vi.mock('$app/server', () => import('#lib/testing/appServer.ts'));

vi.mock('#lib/nhost/server.ts', () => ({
  createNhostClient: () => ({
    getUserSession: () => client.session,
    auth: client.auth,
    graphql: client.graphql,
    storage: client.storage,
  }),
  getVerifiedUser: async () => client.verifiedUser,
  updateSessionUser,
}));

const signOut = vi.hoisted(() => vi.fn());

vi.mock('#lib/nhost/actions.remote.ts', () => ({ signOut }));

beforeEach(() => {
  client.session = { user: { id: 'user-1' } };
  client.verifiedUser = { id: 'user-1', email: 'user@example.com' };
  for (const fn of [
    ...Object.values(client.auth),
    ...Object.values(client.storage),
  ]) {
    fn.mockReset();
  }
  client.graphql.request.mockReset();
  updateSessionUser.mockReset();
  signOut.mockReset();
  signOut.mockResolvedValue({});
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('changeEmail', () => {
  // The link lands on the account page, on this origin, whatever the caller
  // sent: the redirect is not taken from the arguments at all.
  it('sends the confirmation link back to the account page', async () => {
    client.auth.changeUserEmail.mockResolvedValueOnce({ body: {} });

    expect(await changeEmail('new@example.com')).toEqual({ success: true });
    expect(client.auth.changeUserEmail).toHaveBeenCalledWith({
      newEmail: 'new@example.com',
      options: { redirectTo: `${appOrigin()}/account` },
    });
  });
});

describe('updateDisplayName', () => {
  it('updates the session user by id', async () => {
    client.graphql.request.mockResolvedValueOnce({
      body: { data: { updateUser: { id: 'user-1' } } },
    });

    expect(await updateDisplayName('  Ada  ')).toEqual({ success: true });
    expect(client.graphql.request.mock.calls[0]?.[0]).toMatchObject({
      variables: { id: 'user-1', displayName: 'Ada' },
    });
  });
});

describe('uploadAvatar', () => {
  const OLD = '6f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4b';
  const NEW = 'a1b2c3d4-e5f6-4a7b-8c9d-0e1f2a3b4c5d';

  const image = (size = 10, type = 'image/png') => ({
    avatar: new File([new Uint8Array(size)], 'me.png', { type }),
  });

  // SVG can carry script, and the avatar route serves the file on this app's
  // origin.
  it('refuses an SVG before uploading', async () => {
    expect((await uploadAvatar(image(10, 'image/svg+xml'))).error).toBe(
      'Use a PNG, JPEG, WebP or AVIF image.',
    );
    expect(client.storage.uploadFiles).not.toHaveBeenCalled();
  });

  // Storage cannot resize a GIF, so it would upload and never display.
  it('refuses a GIF before uploading', async () => {
    expect((await uploadAvatar(image(10, 'image/gif'))).error).toBe(
      'Use a PNG, JPEG, WebP or AVIF image.',
    );
    expect(client.storage.uploadFiles).not.toHaveBeenCalled();
  });

  // A caller can declare any type, so the one storage read from the bytes
  // decides.
  it('drops an upload storage finds is not an image, leaving the account alone', async () => {
    client.verifiedUser = { id: 'user-1', avatarUrl: `/api/avatar/${OLD}` };
    client.storage.uploadFiles.mockResolvedValueOnce({
      body: { processedFiles: [{ id: NEW, mimeType: 'text/html' }] },
    });
    client.storage.deleteFile.mockResolvedValueOnce({ body: undefined });

    expect((await uploadAvatar(image())).error).toBe(
      'Use a PNG, JPEG, WebP or AVIF image.',
    );
    expect(client.storage.deleteFile).toHaveBeenCalledWith(NEW);
    expect(client.storage.deleteFile).not.toHaveBeenCalledWith(OLD);
    expect(client.graphql.request).not.toHaveBeenCalled();
    expect(updateSessionUser).not.toHaveBeenCalled();
  });

  it('stores the file, points the account at the avatar route, and drops the old one', async () => {
    client.verifiedUser = { id: 'user-1', avatarUrl: `/api/avatar/${OLD}` };
    client.storage.uploadFiles.mockResolvedValueOnce({
      body: { processedFiles: [{ id: NEW, mimeType: 'image/png' }] },
    });
    client.graphql.request.mockResolvedValueOnce({
      body: { data: { updateUser: { id: 'user-1' } } },
    });
    client.storage.deleteFile.mockResolvedValueOnce({ body: undefined });

    expect(await uploadAvatar(image())).toEqual({ success: true });
    expect(client.storage.uploadFiles.mock.calls[0]?.[0]).toMatchObject({
      'bucket-id': 'default',
    });
    expect(client.graphql.request.mock.calls[0]?.[0]).toMatchObject({
      variables: { id: 'user-1', avatarUrl: `/api/avatar/${NEW}` },
    });
    expect(client.storage.deleteFile).toHaveBeenCalledWith(OLD);
    expect(client.storage.deleteFile).not.toHaveBeenCalledWith(NEW);
    expect(updateSessionUser).toHaveBeenCalledWith(expect.anything(), {
      avatarUrl: `/api/avatar/${NEW}`,
    });
  });
});

describe('removeAvatar', () => {
  const MINE = '6f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4b';

  beforeEach(() => {
    client.verifiedUser = { id: 'user-1', avatarUrl: `/api/avatar/${MINE}` };
  });

  it('clears the account first, then deletes the file', async () => {
    client.graphql.request.mockResolvedValueOnce({
      body: { data: { updateUser: { id: 'user-1' } } },
    });
    client.storage.deleteFile.mockResolvedValueOnce({ body: undefined });

    expect(await removeAvatar()).toEqual({ success: true });
    expect(client.graphql.request.mock.calls[0]?.[0]).toMatchObject({
      variables: { id: 'user-1', avatarUrl: '' },
    });
    expect(client.storage.deleteFile).toHaveBeenCalledWith(MINE);
    expect(updateSessionUser).toHaveBeenCalledWith(expect.anything(), {
      avatarUrl: '',
    });
  });
});

describe('deleteAccount', () => {
  const MINE = '6f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4b';

  const deleted = () => ({
    body: { data: { deleteUser: { id: 'user-1' } } },
  });

  // The row cascades through the auth schema but not into storage, and once
  // it is gone there is no session left to delete the file with.
  it('deletes the avatar before the row it hangs off', async () => {
    client.verifiedUser = { id: 'user-1', avatarUrl: `/api/avatar/${MINE}` };
    client.storage.deleteFile.mockResolvedValueOnce({ body: undefined });
    client.graphql.request.mockResolvedValueOnce(deleted());

    expect(await deleteAccount()).toEqual({ success: true });
    expect(client.storage.deleteFile).toHaveBeenCalledWith(MINE);
    expect(client.storage.deleteFile.mock.invocationCallOrder[0]).toBeLessThan(
      client.graphql.request.mock.invocationCallOrder[0] ?? 0,
    );
  });
});

describe('listSessions', () => {
  beforeEach(() => {
    client.session = { refreshTokenId: 'this-one', user: { id: 'user-1' } };
  });

  it('marks the session in use', async () => {
    client.graphql.request.mockResolvedValueOnce({
      body: {
        data: {
          authRefreshTokens: [
            { id: 'other', createdAt: '2026-10-01T00:00:00Z' },
            { id: 'this-one', createdAt: '2026-10-02T00:00:00Z' },
          ],
        },
      },
    });

    expect((await listSessions()).sessions).toEqual([
      expect.objectContaining({ id: 'other', current: false }),
      expect.objectContaining({ id: 'this-one', current: true }),
    ]);
  });
});

describe('signOutSession', () => {
  beforeEach(() => {
    client.session = { refreshTokenId: 'this-one', user: { id: 'user-1' } };
  });

  // Deleting the row under this browser would leave it holding cookies for a
  // session that no longer exists.
  it('refuses the session in use', async () => {
    expect((await signOutSession('this-one')).error).toContain(
      'Sign out from the menu',
    );
    expect(client.graphql.request).not.toHaveBeenCalled();
  });
});
