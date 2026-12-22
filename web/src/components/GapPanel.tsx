import { useEffect, useRef, useState, type RefObject } from 'react';
import { X } from 'lucide-react';
import { plural } from '@lingui/core/macro';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import type { ChapterNarration } from '../api/narration';
import { hasAudio } from '../lib/narrationState';
import type { useGapReview } from '../hooks/useGapReview';
import type { PreviewItem } from '../lib/chapterGaps';
import { ConfirmDialog } from './ConfirmDialog';
import { iconButton } from './Menu';

type Review = ReturnType<typeof useGapReview>;

interface Props {
  review: Review;
  /** True when the last bulk split can still be undone. */
  canUndo: boolean;
  /** True while narration runs; bulk changes wait for it. */
  narrating: boolean;
  narration?: Map<string, ChapterNarration>;
  onClose: () => void;
  /** The panel itself, so that choosing the menu item again can bring the focus back to it. */
  root: RefObject<HTMLElement | null>;
}

const SHOWN = 40;

function range(item: PreviewItem) {
  return `${item.numbers[0]}–${item.numbers[item.numbers.length - 1]}`;
}

/** Chapter-number review: finds jumps, previews the headings hidden inside chapters, splits them in bulk. */
export function GapPanel({ review, canUndo, narrating, narration, onClose, root }: Props) {
  const { t } = useLingui();
  const [confirm, setConfirm] = useState<'split' | 'undo' | null>(null);
  const { gaps, preview } = review;
  const total = preview.reduce((n, i) => n + i.cuts.length, 0);
  const withAudio = preview.filter((i) => hasAudio(narration?.get(i.id))).length;
  const problems = preview.filter((i) => i.problem).length;
  // Splitting and undoing take away the button that was used: the focus stays in the panel instead of on the page.
  const acted = useRef(false);
  useEffect(() => {
    if (acted.current && !review.busy && (!document.activeElement || document.activeElement === document.body)) {
      acted.current = false;
      root.current?.focus({ preventScroll: true });
    }
  }, [root, review.busy, canUndo, preview.length]);
  useEffect(() => root.current?.focus({ preventScroll: true }), [root]); // it opened from a menu, whose button is far away
  const disabled = review.busy || narrating;
  const problemText = (p: string) =>
    p === 'no-number'
      ? t`a heading has no number`
      : p === 'sequence'
        ? t`numbers are not consecutive`
        : t`still missing numbers before the next chapter`;

  return (
    <section
      ref={root}
      tabIndex={-1}
      onKeyDown={(e) => {
        // Only from inside the panel: Escape elsewhere belongs to what is there. A dialog keeps its own.
        if (e.key !== 'Escape' || e.defaultPrevented || e.nativeEvent.isComposing) return;
        e.preventDefault();
        onClose();
      }}
      className="grid outline-none focus-visible:outline focus-visible:-outline-offset-1 focus-visible:outline-primary grid-cols-[minmax(0,1fr)] gap-2 border-b border-surface-high bg-surface-low p-3"
      aria-label={t`Chapter numbers`}
    >
      <div className="flex items-center justify-between">
        <h3 className="text-sm font-semibold">
          <Trans>Chapter numbers</Trans>
        </h3>
        <button type="button" aria-label={t`Close chapter numbers`} title={t`Close chapter numbers`} onClick={onClose} className={iconButton}>
          <X aria-hidden="true" className="size-4" />
        </button>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <input
          aria-label={t`Chapter number pattern`}
          value={review.pattern}
          onChange={(e) => review.setPattern(e.target.value)}
          className="min-h-9 w-full rounded-lg bg-surface-high px-3 text-sm"
        />
        {!review.patternValid ? (
          <span role="alert" className="text-sm text-error">
            <Trans>Invalid pattern</Trans>
          </span>
        ) : (
          <span role="status" className="text-sm text-on-surface-variant">
            {gaps.count === 0 ? <Trans>No gaps in chapter numbers.</Trans> : <Trans>Gaps found: {gaps.count}</Trans>}
          </span>
        )}
        <label className="flex min-h-8 items-center gap-2 text-sm">
          <input type="checkbox" className="size-4 accent-accent" checked={review.onlyGaps} onChange={(e) => review.setOnlyGaps(e.target.checked)} />
          <Trans>Show only gaps</Trans>
        </label>
        <button
          type="button"
          disabled={disabled || gaps.count === 0}
          onClick={review.runScan}
          className="min-h-8 rounded-lg bg-surface-high px-3 text-sm disabled:opacity-50"
        >
          <Trans>Find hidden headings</Trans>
        </button>
        {canUndo ? (
          <button type="button" disabled={disabled} onClick={() => setConfirm('undo')} className="min-h-8 rounded-lg px-3 text-sm text-primary disabled:opacity-50">
            <Trans>Undo last bulk split</Trans>
          </button>
        ) : null}
      </div>
      {narrating ? (
        <p role="note" className="text-sm text-on-surface-variant">
          <Trans>Narration is running; splitting chapters waits until it finishes.</Trans>
        </p>
      ) : null}
      {review.notice ? (
        <p role="status" className="text-sm text-on-surface-variant">
          {review.notice}
        </p>
      ) : null}
      {review.scan && preview.length === 0 ? (
        <p role="status" className="text-sm text-on-surface-variant">
          <Trans>No headings found inside the chapters before a gap.</Trans>
        </p>
      ) : null}
      {preview.length > 0 ? (
        <div className="grid gap-2">
          <p className="text-sm">
            <Plural value={preview.length} one="# chapter contains headings." other="# chapters contain headings." />{' '}
            <Plural value={total} one="Splitting creates # new chapter." other="Splitting creates # new chapters." />
          </p>
          <ul className="grid max-h-64 gap-1 overflow-auto text-sm">
            {preview.slice(0, SHOWN).map((i) => (
              <li key={i.id} className={i.problem ? 'text-error' : 'text-on-surface-variant'}>
                {i.title} → {range(i)} ({i.cuts.length + 1}){i.problem ? ` ⚠ ${problemText(i.problem)}` : ' ✓'}
              </li>
            ))}
            {preview.length > SHOWN ? (
              <li className="text-outline">
                <Trans>… and {preview.length - SHOWN} more</Trans>
              </li>
            ) : null}
          </ul>
          {problems > 0 ? (
            <p role="note" className="text-sm text-error">
              <Plural
                value={problems}
                one="# chapter would still have numbering problems after the split. The headings found are still split."
                other="# chapters would still have numbering problems after the split. The headings found are still split."
              />
            </p>
          ) : null}
          {withAudio > 0 ? (
            <p role="note" className="text-sm text-on-surface-variant">
              <Plural
                value={withAudio}
                one="# of these chapters has audio. It becomes outdated after the split; narrate it again."
                other="# of these chapters have audio. It becomes outdated after the split; narrate them again."
              />
            </p>
          ) : null}
          <div>
            <button
              type="button"
              disabled={disabled}
              onClick={() => setConfirm('split')}
              className="min-h-8 rounded-lg bg-accent px-3 text-sm font-semibold text-on-primary disabled:opacity-50"
            >
              <Trans>Split all ({total})</Trans>
            </button>
          </div>
        </div>
      ) : null}
      {confirm === 'split' ? (
        <ConfirmDialog
          title={plural(preview.length, { one: 'Split # chapter?', other: 'Split # chapters?' })}
          confirmLabel={t`Split`}
          onCancel={() => setConfirm(null)}
          onConfirm={() => {
            setConfirm(null);
            acted.current = true;
            void review.apply(preview);
          }}
        >
          <Plural value={total} one="This creates # new chapter." other="This creates # new chapters." />{' '}
          <Trans>You can undo the last bulk split afterwards.</Trans>
        </ConfirmDialog>
      ) : null}
      {confirm === 'undo' ? (
        <ConfirmDialog
          title={t`Undo the last bulk split?`}
          confirmLabel={t`Undo`}
          onCancel={() => setConfirm(null)}
          onConfirm={() => {
            setConfirm(null);
            acted.current = true;
            void review.undo();
          }}
        >
          <Trans>The chapters it created are removed together with their audio, and the split chapters get their old text back. Later edits to those chapters are lost.</Trans>
        </ConfirmDialog>
      ) : null}
    </section>
  );
}
