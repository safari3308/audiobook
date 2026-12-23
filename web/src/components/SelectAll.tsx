import { useLayoutEffect, useRef } from 'react';
import { useLingui } from '@lingui/react/macro';

interface Props {
  /** Rows the list shows. */
  shown: number;
  /** How many of them are selected. */
  chosen: number;
  onToggle: () => void;
}

/** The checkbox at the head of the Chapter list: takes every shown row, or lets all of them go. */
export function SelectAll({ shown, chosen, onToggle }: Props) {
  const { t } = useLingui();
  const box = useRef<HTMLInputElement>(null);
  // No attribute says "partly ticked", and a click resets the property, so it is set after every render.
  useLayoutEffect(() => {
    if (box.current) box.current.indeterminate = chosen > 0 && chosen < shown;
  });
  return (
    <input
      ref={box}
      type="checkbox"
      checked={shown > 0 && chosen === shown}
      disabled={shown === 0}
      aria-label={t`Select all shown chapters`}
      title={t`Select all shown chapters`}
      onChange={onToggle}
      className="size-4 accent-accent"
    />
  );
}
