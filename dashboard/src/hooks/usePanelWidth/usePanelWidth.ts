import { useEffect, useState } from 'react';

interface PanelOptions {
  storageKey?: string;
  defaultWidth: number;
  min: number;
  max: number;
}

export default function usePanelWidth({
  storageKey,
  defaultWidth,
  min,
  max,
}: PanelOptions) {
  const [width, setWidth] = useState(defaultWidth);
  // Stays at the last chosen size while a drag changes `width`.
  const [committedWidth, setCommittedWidth] = useState(defaultWidth);
  useEffect(() => {
    if (!storageKey) {
      return;
    }
    try {
      const value = Number(window.localStorage.getItem(storageKey));
      if (Number.isFinite(value) && value > 0) {
        const stored = Math.min(max, Math.max(min, Math.round(value)));
        setWidth(stored);
        setCommittedWidth(stored);
      }
    } catch {
      // Storage is optional.
    }
  }, [storageKey, min, max]);

  function commitWidth(next: number) {
    setWidth(next);
    setCommittedWidth(next);
    if (storageKey) {
      try {
        window.localStorage.setItem(storageKey, String(next));
      } catch {
        // Keep the new size for this session.
      }
    }
  }
  return {
    width,
    committedWidth,
    min,
    max,
    defaultWidth,
    setWidth,
    commitWidth,
  };
}
