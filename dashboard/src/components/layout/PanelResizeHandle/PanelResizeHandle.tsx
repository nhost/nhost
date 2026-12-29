import { type KeyboardEvent, type PointerEvent, useRef } from 'react';
import type { usePanelWidth } from '@/hooks/usePanelWidth';
import { cn } from '@/lib/utils';

export type PanelWidth = ReturnType<typeof usePanelWidth>;

interface PanelResizeHandleProps {
  panel: PanelWidth;
  label: string;
  edge: 'left' | 'right';
  className?: string;
}

const STEP = 16;

function clamp({ min, max }: PanelWidth, width: number) {
  return Math.min(max, Math.max(min, Math.round(width)));
}

function useDrag(panel: PanelWidth, direction: 1 | -1) {
  const { width, setWidth, commitWidth } = panel;
  const origin = useRef(0);
  // The panel can be narrower than its saved width, so a click without a move
  // must not replace that width.
  const moved = useRef(false);

  function onPointerDown(e: PointerEvent<HTMLHRElement>) {
    if (e.button !== 0) {
      return;
    }
    e.preventDefault();
    e.currentTarget.setPointerCapture(e.pointerId);
    origin.current = width - direction * e.clientX;
    moved.current = false;
  }

  function onPointerMove(e: PointerEvent<HTMLHRElement>) {
    const next = clamp(panel, origin.current + direction * e.clientX);
    if (e.currentTarget.hasPointerCapture(e.pointerId) && next !== width) {
      moved.current = true;
      setWidth(next);
    }
  }

  function finish(next: number) {
    if (moved.current) {
      moved.current = false;
      commitWidth(next);
    }
  }

  return {
    onPointerDown,
    onPointerMove,
    onPointerUp: (e: PointerEvent<HTMLHRElement>) => {
      onPointerMove(e);
      finish(clamp(panel, origin.current + direction * e.clientX));
    },
    onPointerCancel: () => finish(width),
  };
}

export default function PanelResizeHandle({
  panel,
  label,
  edge,
  className,
}: PanelResizeHandleProps) {
  const { min, max, width, defaultWidth, commitWidth } = panel;
  const direction = edge === 'right' ? 1 : -1;
  const drag = useDrag(panel, direction);

  function handleKey(e: KeyboardEvent<HTMLHRElement>) {
    const next = new Map([
      ['ArrowLeft', width - direction * STEP],
      ['ArrowRight', width + direction * STEP],
      ['Home', min],
      ['End', max],
    ]).get(e.key);
    if (next === undefined) {
      return;
    }
    e.preventDefault();
    const size = clamp(panel, next);
    if (size !== width) {
      commitWidth(size);
    }
  }

  return (
    <hr
      aria-label={label}
      title="Drag to resize. Double-click to reset."
      aria-orientation="vertical"
      aria-valuemin={min}
      aria-valuemax={max}
      aria-valuenow={width}
      tabIndex={0}
      {...drag}
      onDoubleClick={() => commitWidth(clamp(panel, defaultWidth))}
      onKeyDown={handleKey}
      className={cn(
        'absolute top-0 z-10 m-0 h-full w-1.5 cursor-col-resize touch-none select-none border-0 after:absolute after:inset-y-0 after:w-0.5 hover:after:bg-primary focus-visible:outline-none focus-visible:after:bg-primary active:after:bg-primary',
        edge === 'right' ? 'right-0 after:right-0' : 'left-0 after:left-0',
        className,
      )}
    />
  );
}
