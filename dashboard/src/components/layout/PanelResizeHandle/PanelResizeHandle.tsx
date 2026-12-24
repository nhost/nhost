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

export default function PanelResizeHandle({
  panel,
  label,
  edge,
  className,
}: PanelResizeHandleProps) {
  const { min, max, width, defaultWidth, setWidth, commitWidth } = panel;
  const origin = useRef(0);
  const direction = edge === 'right' ? 1 : -1;
  const clamp = (n: number) => Math.min(max, Math.max(min, Math.round(n)));
  const sizeAt = (e: PointerEvent<HTMLHRElement>) =>
    clamp(origin.current + direction * e.clientX);
  function handleKey(e: KeyboardEvent<HTMLHRElement>) {
    const next = new Map([
      ['ArrowLeft', width - direction * STEP],
      ['ArrowRight', width + direction * STEP],
      ['Home', min],
      ['End', max],
    ]).get(e.key);
    if (next !== undefined) {
      e.preventDefault();
      commitWidth(clamp(next));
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
      onPointerDown={(e) => {
        if (e.button !== 0) {
          return;
        }
        e.preventDefault();
        e.currentTarget.setPointerCapture(e.pointerId);
        origin.current = width - direction * e.clientX;
      }}
      onPointerMove={(e) => {
        if (e.currentTarget.hasPointerCapture(e.pointerId)) {
          setWidth(sizeAt(e));
        }
      }}
      onPointerUp={(e) => {
        if (e.currentTarget.hasPointerCapture(e.pointerId)) {
          commitWidth(sizeAt(e));
        }
      }}
      onPointerCancel={() => commitWidth(width)}
      onDoubleClick={() => commitWidth(clamp(defaultWidth))}
      onKeyDown={handleKey}
      className={cn(
        'absolute top-0 z-10 m-0 h-full w-1.5 cursor-col-resize touch-none select-none border-0 after:absolute after:inset-y-0 after:w-0.5 hover:after:bg-primary focus-visible:outline-none focus-visible:after:bg-primary active:after:bg-primary',
        edge === 'right' ? 'right-0 after:right-0' : 'left-0 after:left-0',
        className,
      )}
    />
  );
}
