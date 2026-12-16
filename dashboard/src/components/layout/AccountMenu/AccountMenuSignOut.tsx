import { useApolloClient } from '@apollo/client';
import { LogOut } from 'lucide-react';
import { Button } from '@/components/ui/v3/button';
import { useAuthentication } from '@/providers/Authentication';

export default function AccountMenuSignOut() {
  const apolloClient = useApolloClient();
  const { signout } = useAuthentication();

  async function handleSignOut() {
    await apolloClient.clearStore();
    await signout();
  }

  return (
    <div className="p-2">
      <Button variant="menu-destructive" onClick={handleSignOut}>
        <LogOut className="h-4 w-4" />
        Sign out
      </Button>
    </div>
  );
}
