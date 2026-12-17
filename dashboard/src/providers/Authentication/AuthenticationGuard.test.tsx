import { vi } from 'vitest';
import { mockRouter } from '@/tests/mocks';
import { render, screen } from '@/tests/testUtils';
import {
  AuthenticationContext,
  type AuthenticationContextType,
} from './AuthenticationContext';
import AuthenticationGuard from './AuthenticationGuard';

function guard(state: Partial<AuthenticationContextType>) {
  return (
    <AuthenticationContext.Provider
      value={{
        session: null,
        user: null,
        isLoading: false,
        isSigningOut: false,
        isAuthenticated: false,
        signout: vi.fn(),
        updateSession: vi.fn(),
        ...state,
      }}
    >
      <AuthenticationGuard>Private content</AuthenticationGuard>
    </AuthenticationContext.Provider>
  );
}

afterEach(() => vi.clearAllMocks());

it('waits for session initialization before redirecting a signed-out visitor', () => {
  const { rerender } = render(guard({ isLoading: true }));
  expect(screen.queryByText('Private content')).not.toBeInTheDocument();
  expect(mockRouter.push).not.toHaveBeenCalled();

  rerender(guard({}));
  expect(screen.queryByText('Private content')).not.toBeInTheDocument();
  expect(mockRouter.push).toHaveBeenCalledWith('/signin');
});

it('hides content during sign-out without duplicating the provider redirect', () => {
  const { rerender } = render(guard({ isAuthenticated: true }));
  expect(screen.getByText('Private content')).toBeVisible();

  rerender(guard({ isSigningOut: true }));
  expect(screen.queryByText('Private content')).not.toBeInTheDocument();
  expect(mockRouter.push).not.toHaveBeenCalled();

  rerender(guard({ isSigningOut: false }));
  expect(screen.queryByText('Private content')).not.toBeInTheDocument();
  expect(mockRouter.push).toHaveBeenCalledExactlyOnceWith('/signin');
});
