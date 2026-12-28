import {
  type ComponentPropsWithoutRef,
  type ReactNode,
  type Ref,
  useState,
} from 'react';
import { Popover, PopoverContent } from '@/components/ui/v3/popover';
import AccountMenuContent from './AccountMenuContent';
import AccountMenuTrigger from './AccountMenuTrigger';
import AccountMenuUserInfo from './AccountMenuUserInfo';

export interface AccountMenuProps {
  /** Rendered between the user info and the account actions. */
  children?: ReactNode;
  triggerRef?: Ref<HTMLButtonElement>;
  onCloseAutoFocus?: ComponentPropsWithoutRef<
    typeof PopoverContent
  >['onCloseAutoFocus'];
}

function AccountMenu({
  children,
  triggerRef,
  onCloseAutoFocus,
}: AccountMenuProps) {
  const [open, setOpen] = useState(false);

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <AccountMenuTrigger triggerRef={triggerRef} />

      <PopoverContent
        align="end"
        className="mt-1 w-full max-w-xs p-0"
        onCloseAutoFocus={onCloseAutoFocus}
      >
        <AccountMenuUserInfo />
        {children}
        <AccountMenuContent onNavigate={() => setOpen(false)} />
      </PopoverContent>
    </Popover>
  );
}

export default AccountMenu;
