import { useLayoutEffect, useRef, type KeyboardEvent } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import { cutView, type HeadingRow } from '../lib/chapterCheck';

interface Props {
  /** The heading to show; undefined while a whole Chapter is active. */
  row: HeadingRow | undefined;
  /** The text of its paragraph; null while it loads. */
  text: string | null;
  error: string;
  /** Ends the heading at a position of the paragraph. */
  onEnd: (end: number) => void;
}

/** A heading at its place in the text. Choosing a word ends the heading there; the title follows. */
export function HeadingPlace({ row, text, error, onEnd }: Props) {
  const { t } = useLingui();
  const root = useRef<HTMLElement>(null);
  const words = useRef<HTMLSpanElement>(null);
  const view = row && text !== null ? cutView(text, row) : null;
  const chosen = view && row ? Math.max(0, view.words.filter((w) => w.end <= row.headingEnd).length - 1) : 0;

  // A long text before the cut must not push the heading out of sight.
  const shown = view !== null;
  useLayoutEffect(() => {
    if (shown && root.current && words.current) root.current.scrollTop = words.current.offsetTop - 60;
  }, [shown]);

  function onKeyDown(e: KeyboardEvent) {
    if (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft') return;
    if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
    const all = Array.from(words.current?.querySelectorAll('button') ?? []);
    const to = all[all.indexOf(e.target as HTMLButtonElement) + (e.key === 'ArrowRight' ? 1 : -1)];
    e.preventDefault();
    to?.focus();
  }

  return (
    <section ref={root} aria-label={t`Place in the text`} className="relative h-44 shrink-0 overflow-y-auto border-t border-surface-high bg-surface-low px-4 py-3 text-sm">
      {error ? (
        <p role="alert" className="text-error">
          {error}
        </p>
      ) : !row ? (
        <p className="text-on-surface-variant">
          <Trans>Choose a heading to see its place in the text.</Trans>
        </p>
      ) : text === null ? (
        <p className="text-on-surface-variant">
          <Trans>Loading…</Trans>
        </p>
      ) : view === null ? (
        <p className="text-on-surface-variant">
          <Trans>This text has changed. Search again.</Trans>
        </p>
      ) : (
        <>
          <p className="mb-2 text-xs text-on-surface-variant">
            <Trans>The heading is marked. Click the word where it should end.</Trans>
          </p>
          <p className="leading-relaxed">
            <span className="text-on-surface-variant">{view.before}</span>
            <span aria-hidden="true" className="mx-0.5 border-l-2 border-accent" />
            <span ref={words} role="group" aria-label={t`End of the heading`} onKeyDown={onKeyDown}>
              {view.words.map((w, i) => {
                const word = w.text;
                return (
                  <span key={w.end} className={i <= chosen ? 'bg-accent/30 font-semibold' : 'text-on-surface-variant'}>
                    <button
                      type="button"
                      tabIndex={i === chosen ? 0 : -1}
                      aria-pressed={i === chosen}
                      aria-label={t`End the heading after ${word}`}
                      onClick={() => onEnd(w.end)}
                      className="inline cursor-pointer hover:underline focus-visible:outline focus-visible:outline-primary"
                    >
                      {word}
                    </button>
                    {w.space ? ' ' : ''}
                  </span>
                );
              })}
            </span>
            <span className="text-on-surface-variant">{view.after}</span>
          </p>
        </>
      )}
    </section>
  );
}
