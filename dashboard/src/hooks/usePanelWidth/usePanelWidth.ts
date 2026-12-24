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
  useEffect(() => {
    if (!storageKey) {
      return;
    }
    try {
      const value = Number(window.localStorage.getItem(storageKey));
      if (Number.isFinite(value) && value > 0) {
        setWidth(Math.min(max, Math.max(min, Math.round(value))));
      }
    } catch {
      // Storage is optional.
    }
  }, [storageKey, min, max]);

  function commitWidth(next: number) {
    setWidth(next);
    if (storageKey) {
      try {
        window.localStorage.setItem(storageKey, String(next));
      } catch {
        // Keep the new size for this session.
      }
    }
  }
  return { width, min, max, defaultWidth, setWidth, commitWidth };
}
