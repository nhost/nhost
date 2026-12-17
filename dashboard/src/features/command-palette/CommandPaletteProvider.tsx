import { createContext, type ReactNode, useContext } from 'react';
import { CommandPalette } from './components/CommandPalette';
import CommandPaletteIconTrigger from './components/CommandPaletteIconTrigger';
import CommandPaletteTrigger from './components/CommandPaletteTrigger';
import { useCommandPalette } from './hooks/useCommandPalette';

const OpenPaletteContext = createContext<VoidFunction | null>(null);

export function CommandPaletteProvider({ children }: { children: ReactNode }) {
  const { openCommandPalette, paletteProps } = useCommandPalette();
  return (
    <OpenPaletteContext.Provider value={openCommandPalette}>
      {children}
      <CommandPalette {...paletteProps} />
    </OpenPaletteContext.Provider>
  );
}

export function NavigationSearch({
  collapsed = false,
  onSelect,
}: {
  collapsed?: boolean;
  onSelect?: VoidFunction;
}) {
  const open = useContext(OpenPaletteContext);
  if (!open) {
    return null;
  }
  function handleOpen() {
    onSelect?.();
    open?.();
  }
  return collapsed ? (
    <div className="flex justify-center">
      <CommandPaletteIconTrigger onOpen={handleOpen} />
    </div>
  ) : (
    <CommandPaletteTrigger className="w-full" onOpen={handleOpen} />
  );
}
