import { type PointerEvent, useEffect, useRef, useState } from 'react';

const SHOW_DELAY = 150;
const HIDE_DELAY = 400;

export type AutoHide = NonNullable<ReturnType<typeof useAutoHide>>;

// Slides floating chat out of the way while the mouse is elsewhere.
export default function useAutoHide(active: boolean) {
  const [hidden, setHidden] = useState(false);
  const timer = useRef<number>(undefined);

  useEffect(() => {
    if (!active) {
      return;
    }
    return () => {
      window.clearTimeout(timer.current);
      setHidden(false);
    };
  }, [active]);

  if (!active) {
    return undefined;
  }

  function change(next: boolean) {
    window.clearTimeout(timer.current);
    setHidden(next);
  }

  // A finger enters and leaves on every tap, so only hovering pointers count.
  function hover(event: PointerEvent, next: boolean, delay: number) {
    if (event.pointerType === 'touch') {
      return;
    }
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setHidden(next), delay);
  }

  return {
    hidden,
    show: () => change(false),
    hide: () => change(true),
    hoverProps: {
      onPointerEnter: (event: PointerEvent) => hover(event, false, SHOW_DELAY),
      onPointerLeave: (event: PointerEvent) => hover(event, true, HIDE_DELAY),
    },
  };
}
