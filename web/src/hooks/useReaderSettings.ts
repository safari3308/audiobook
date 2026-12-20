import { useCallback, useState } from 'react';

const KEY = 'audiobook.reader';

export interface ReaderSettings {
  /** 0 to 3: small, medium, large, extra large. */
  size: number;
  /** 0 to 2: tight, normal, relaxed. */
  spacing: number;
}

const defaults: ReaderSettings = { size: 1, spacing: 1 };

const inRange = (v: unknown, max: number, fallback: number) =>
  typeof v === 'number' && Number.isInteger(v) && v >= 0 && v <= max ? v : fallback;

export function loadReaderSettings(): ReaderSettings {
  try {
    const raw = JSON.parse(localStorage.getItem(KEY) ?? '{}') as Partial<ReaderSettings>;
    return { size: inRange(raw.size, 3, defaults.size), spacing: inRange(raw.spacing, 2, defaults.spacing) };
  } catch {
    return defaults;
  }
}

export const sizeClasses = ['text-base', 'text-lg', 'text-xl', 'text-2xl'];
export const spacingClasses = ['leading-snug', 'leading-relaxed', 'leading-loose'];

export function useReaderSettings() {
  const [settings, setSettings] = useState(loadReaderSettings);
  const update = useCallback((patch: Partial<ReaderSettings>) => {
    setSettings((current) => {
      const next = { ...current, ...patch };
      localStorage.setItem(KEY, JSON.stringify(next));
      return next;
    });
  }, []);
  return [settings, update] as const;
}
