import type { RefObject } from 'react';
import { ArrowDown, ArrowUp, X } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import { iconButton } from './Menu';

interface Props {
  pattern: string;
  onPattern: (value: string) => void;
  /** Why the pattern is unusable; empty when fine. */
  patternError: string;
  matchCount: number;
  /** Zero-based position of the current match, or -1 when there is none. */
  current: number;
  onStep: (delta: 1 | -1) => void;
  /** Matches a split can start at (the first paragraph never counts). */
  splittable: number;
  /** True while a debounced pattern has not yet been compiled and matched. */
  pending?: boolean;
  busy: boolean;
  onSplitAll: () => void;
  onClose: () => void;
  input: RefObject<HTMLInputElement | null>;
}

/** Searches the Chapter's paragraphs with a regular expression, and splits the Chapter at the matches. */
export function FindRow(p: Props) {
  const { t } = useLingui();
  return (
    <div
      role="search"
      aria-label={t`Find in chapter`}
      onKeyDown={(e) => {
        if (e.key !== 'Escape' || e.nativeEvent.isComposing) return;
        e.preventDefault();
        p.onClose();
      }}
      className="flex min-h-11 shrink-0 flex-wrap items-center gap-2 border-b border-surface-high bg-surface-low px-3 py-1"
    >
      <input
        ref={p.input}
        type="search"
        aria-label={t`Search paragraphs (regular expression)`}
        placeholder={t`Search, e.g. ^Chương \\d+`}
        value={p.pattern}
        onChange={(e) => p.onPattern(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Enter') {
            e.preventDefault();
            p.onStep(e.shiftKey ? -1 : 1);
          }
        }}
        className="min-h-8 min-w-40 flex-1 rounded-lg bg-surface-high px-3 text-sm"
      />
      {!p.pending && p.patternError ? (
        <span role="alert" className="text-sm text-error">
          {p.patternError === 'empty' ? t`Pattern matches empty text` : p.patternError}
        </span>
      ) : p.pattern && !p.pending ? (
        <span role="status" className="text-sm text-on-surface-variant">
          {p.matchCount === 0 ? t`No matches` : t`${p.current + 1} of ${p.matchCount}`}
        </span>
      ) : null}
      <button type="button" aria-label={t`Previous match`} title={t`Previous match`} disabled={p.matchCount === 0} className={`${iconButton} disabled:opacity-40`} onClick={() => p.onStep(-1)}>
        <ArrowUp aria-hidden="true" className="size-4" />
      </button>
      <button type="button" aria-label={t`Next match`} title={t`Next match`} disabled={p.matchCount === 0} className={`${iconButton} disabled:opacity-40`} onClick={() => p.onStep(1)}>
        <ArrowDown aria-hidden="true" className="size-4" />
      </button>
      {p.splittable > 0 ? (
        <button type="button" disabled={p.busy} className="min-h-8 rounded-lg bg-accent px-3 text-sm font-semibold text-on-primary disabled:opacity-50" onClick={p.onSplitAll}>
          <Trans>Split at all matches ({p.splittable})</Trans>
        </button>
      ) : null}
      <button type="button" aria-label={t`Close find`} title={t`Close find`} onClick={p.onClose} className={iconButton}>
        <X aria-hidden="true" className="size-4" />
      </button>
    </div>
  );
}
