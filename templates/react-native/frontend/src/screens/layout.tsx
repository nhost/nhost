import { Stack } from 'expo-router';
import * as SplashScreen from 'expo-splash-screen';
import { StatusBar } from 'expo-status-bar';
import { StrictMode, useEffect, useState } from 'react';
import { navOptions } from '@/components/Nav';
import { screenLayout } from '@/components/ScreenLayout';
import ToastProvider from '@/components/Toast';
import AuthProvider, { useSession } from '@/lib/nhost/AuthProvider';
import { settleInitialLink } from '@/lib/nhost/links';
import { startSession } from '@/lib/nhost/startSession';

// No screen shows a session that is about to change, so the splash stays up
// until startup has settled it and the link that opened the app, if any, has
// been handled.
SplashScreen.preventAutoHideAsync().catch((err: unknown) => {
  console.error('Could not keep the splash screen up:', err);
});

// Inside the provider, so the header knows whether there is an account to
// show.
function AppStack() {
  const signedIn = useSession() !== null;

  return (
    <Stack
      screenOptions={(props) => navOptions(props, signedIn)}
      screenLayout={(props) => screenLayout(props, ['auth'])}
    />
  );
}

export default function RootLayout() {
  const [started, setStarted] = useState(false);

  useEffect(() => {
    let mounted = true;
    void Promise.all([startSession(), settleInitialLink()]).then(() => {
      if (mounted) {
        setStarted(true);
      }
    });
    return () => {
      mounted = false;
    };
  }, []);

  useEffect(() => {
    if (started) {
      SplashScreen.hide();
    }
  }, [started]);

  if (!started) {
    return null;
  }

  return (
    <StrictMode>
      <AuthProvider>
        {/* Over every screen rather than inside one, whose content scrolls,
            so a toast stays at the foot of the window. */}
        <ToastProvider>
          <AppStack />
        </ToastProvider>
        <StatusBar style="light" />
      </AuthProvider>
    </StrictMode>
  );
}
