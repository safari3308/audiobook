import { useLayoutEffect, useRef } from 'react';
import { useLingui } from '@lingui/react/macro';

interface Props {
  state: 'none' | 'some' | 'all';
  /** There is nothing to take or to let go. */
  disabled: boolean;
  onToggle: () => void;
}

/** The checkbox at the head of the Chapter list: takes every shown row, or lets all of them go. */
export function SelectAll({ state, disabled, onToggle }: Props) {
  const { t } = useLingui();
  const box = useRef<HTMLInputElement>(null);
  // No attribute says "partly ticked", and a click resets the property, so it is set after every render.
  useLayoutEffect(() => {
    if (box.current) box.current.indeterminate = state === 'some';
  });
  return (
    <input
      ref={box}
      type="checkbox"
      checked={state === 'all'}
      // Not `disabled`: the last row can leave the list while this has the focus, which would then be lost.
      aria-disabled={disabled}
      aria-label={t`Select all shown chapters`}
      title={t`Select all shown chapters`}
      onChange={() => !disabled && onToggle()}
      className="size-4 accent-accent aria-disabled:cursor-not-allowed aria-disabled:opacity-50"
    />
  );
}
