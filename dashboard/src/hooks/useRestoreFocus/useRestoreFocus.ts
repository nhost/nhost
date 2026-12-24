import { useCallback, useRef } from 'react';

function getReturnFocusTargets(): HTMLElement[] {
  let element = document.activeElement;

  // A menu item is gone by the time the modal closes, so return to its trigger.
  while (element instanceof HTMLElement) {
    const triggerId = element
      .closest('[role="menu"]')
      ?.getAttribute('aria-labelledby');
    const trigger = triggerId ? document.getElementById(triggerId) : null;

    if (!trigger) {
      break;
    }

    element = trigger;
  }

  if (!(element instanceof HTMLElement) || element === document.body) {
    return [];
  }

  // A popover can close when a drawer opens, removing the opener. Let it
  // nominate a fallback while both the opener and trigger are still mounted.
  const fallbackId = element
    .closest('[data-focus-fallback]')
    ?.getAttribute('data-focus-fallback');
  const fallback = fallbackId ? document.getElementById(fallbackId) : null;
  return fallback ? [element, fallback] : [element];
}

export default function useRestoreFocus() {
  const returnFocusRef = useRef<HTMLElement[]>([]);

  const rememberFocus = useCallback(() => {
    // Already open (e.g. content swapped): keep the original opener.
    if (returnFocusRef.current.length > 0) {
      return;
    }

    returnFocusRef.current = getReturnFocusTargets();
  }, []);

  const restoreFocus = useCallback((event: Event) => {
    const element = returnFocusRef.current.find((target) => target.isConnected);
    returnFocusRef.current = [];

    if (!element) {
      return;
    }

    event.preventDefault();

    // Radix fires this after the exit animation; if the user focused something
    // else meanwhile (e.g. opened a menu), stealing focus back would close it.
    const active = document.activeElement;
    const content =
      event.currentTarget instanceof Node ? event.currentTarget : null;
    if (active && active !== document.body && !content?.contains(active)) {
      return;
    }

    element.focus();
  }, []);

  return { rememberFocus, restoreFocus };
}
