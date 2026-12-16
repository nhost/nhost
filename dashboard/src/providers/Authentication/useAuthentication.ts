import { useContext } from 'react';
import {
  AuthenticationContext,
  type AuthenticationContextType,
} from './AuthenticationContext';

export const useAuthentication = (): AuthenticationContextType => {
  const context = useContext(AuthenticationContext);
  if (!context) {
    throw new Error(
      'useAuthentication must be used within an AuthenticationProvider',
    );
  }
  return context;
};
