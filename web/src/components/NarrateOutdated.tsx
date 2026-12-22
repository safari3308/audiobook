import { useLayoutEffect, useRef, type RefObject } from 'react';
import { useLingui } from '@lingui/react/macro';
import { useNumber } from '../hooks/useNumber';
import { NARRATE_REASON_ID } from './BookActionBar';

interface Props {
  count: number;
  /** Why narration cannot start; empty when it can. */
  blocked: string;
  onNarrate: () => void;
  /** Gets the focus when this button goes away while it has it. */
  fallback: RefObject<HTMLElement | null>;
}

/** The one action for the whole Outdated filter. */
export function NarrateOutdated({ count, blocked, onNarrate, fallback }: Props) {
  const { t } = useLingui();
  const outdatedCount = useNumber()(count);
  const button = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    const own = button.current;
    const next = fallback.current;
    return () => {
      if (own && document.activeElement === own) next?.focus();
    };
  }, [fallback]);
  return (
    <button
      ref={button}
      type="button"
      aria-disabled={blocked !== ''}
      aria-describedby={blocked ? NARRATE_REASON_ID : undefined}
      title={blocked || undefined}
      onClick={() => !blocked && onNarrate()}
      className="mt-2 min-h-8 w-full rounded-lg bg-accent px-3 text-sm font-semibold text-on-primary aria-disabled:cursor-not-allowed aria-disabled:opacity-50"
    >
      {t`Narrate outdated (${outdatedCount})`}
    </button>
  );
}
