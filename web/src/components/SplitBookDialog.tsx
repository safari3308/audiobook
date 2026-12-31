import { useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { Link } from 'react-router-dom';
import { ArrowDown, ArrowUp, Plus, Sparkles, Trash2 } from 'lucide-react';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import type { BookDetail, BookSummary, SplitBookRequest } from '../api/books';
import { useNumber } from '../hooks/useNumber';
import { focusables, useReturnFocus } from '../hooks/useReturnFocus';
import { formatSeriesLabel, normalizeSeriesName } from '../lib/series';
import {
  appendDraftPart,
  createDraftPart,
  moveItem,
  rangeStats,
  splittableChapters,
  suggestSplitParts,
  validateSplitDraft,
  type SplitDraftPart,
  type SplitPartError,
} from '../lib/splitBook';

interface Props {
  book: BookDetail;
  /** True when the source Book currently has any narrated audio. */
  hasAudio: boolean;
  onSubmit: (req: SplitBookRequest) => Promise<BookSummary[]>;
  onClose: () => void;
}

/**
 * Desktop-only modal for dividing a Book into multiple new Books by Chapter range (spec 044 FR-5).
 * Presentational: receives `onSubmit` and performs no direct network or storage calls.
 */
export function SplitBookDialog({ book, hasAudio, onSubmit, onClose }: Props) {
  const { t } = useLingui();
  const number = useNumber();
  const root = useRef<HTMLDivElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  useReturnFocus(root, closeRef);

  const usable = useMemo(() => splittableChapters(book.chapters), [book.chapters]);
  const [parts, setParts] = useState<SplitDraftPart[]>(() => [
    createDraftPart(book.chapters, {
      title: book.title.trim() ? `${book.title.trim()} - 1` : '1',
      series: normalizeSeriesName(book.series) || book.title.trim(),
      seriesIndex: '1',
    }),
  ]);
  const [skipLeaveOut, setSkipLeaveOut] = useState(true);
  const [addIntroduction, setAddIntroduction] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [hint, setHint] = useState('');
  const [created, setCreated] = useState<BookSummary[] | null>(null);

  const validation = useMemo(
    () => validateSplitDraft(parts, book.chapters, skipLeaveOut),
    [parts, book.chapters, skipLeaveOut],
  );

  const errorText: Record<SplitPartError, string> = {
    title: t`Title is required.`,
    range: t`End chapter must be at or after start chapter.`,
    empty: t`This range has no chapters to copy.`,
    seriesIndex: t`Order must be a non-negative number.`,
    seriesLength: t`Series name must be 200 characters or fewer.`,
  };

  function onKeyDown(e: KeyboardEvent) {
    e.stopPropagation();
    if (e.key === 'Escape') {
      e.preventDefault();
      if (!busy) onClose();
    } else if (e.key === 'Tab') {
      const list = focusables(root.current);
      const edge = e.shiftKey ? list[0] : list.at(-1);
      if (document.activeElement === edge) {
        e.preventDefault();
        (e.shiftKey ? list.at(-1) : list[0])?.focus();
      }
    }
  }

  function updatePart(id: string, patch: Partial<SplitDraftPart>) {
    setParts((prev) => prev.map((p) => (p.id === id ? { ...p, ...patch } : p)));
    setError('');
  }

  function handleSuggest() {
    setError('');
    const suggested = suggestSplitParts(book.chapters, book.title, book.series);
    if (suggested.length === 0) {
      setHint(t`No repeated volume prefixes were found in chapter titles.`);
      return;
    }
    setHint(t`Suggested ${number(suggested.length)} books from chapter title prefixes. Review before splitting.`);
    setParts(suggested);
  }

  function handleAdd() {
    setError('');
    setHint('');
    setParts((prev) => [...prev, appendDraftPart(prev, book.chapters, book.title, book.series ?? '')]);
  }

  async function handleSubmit() {
    if (!validation.valid || busy) return;
    setBusy(true);
    setError('');
    try {
      const books = await onSubmit({
        parts: validation.requestParts,
        skipLeaveOut,
        addIntroduction,
      });
      setCreated(books);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  const field = 'min-h-9 w-full rounded-lg border border-surface-highest bg-surface-low px-2.5 text-sm text-on-surface focus:border-accent focus:outline-none';
  const createdCount = created?.length ?? 0;
  const countLabel = number(createdCount);

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4">
      <div
        ref={root}
        role="dialog"
        aria-modal="true"
        aria-labelledby="split-book-title"
        onKeyDown={onKeyDown}
        className="flex max-h-[90vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl bg-surface-high shadow-2xl"
      >
        <div className="flex shrink-0 items-start justify-between gap-4 border-b border-surface-highest px-6 py-4">
          <div className="min-w-0">
            <h2 id="split-book-title" className="text-lg font-semibold">
              <Trans>Split book</Trans>
            </h2>
            <p className="mt-1 text-sm text-on-surface-variant">
              <Trans>Create new books from chapter ranges of “{book.title}”. The source book is left untouched.</Trans>
            </p>
          </div>
          <button
            ref={closeRef}
            type="button"
            disabled={busy}
            aria-label={t`Close`}
            onClick={onClose}
            className="min-h-9 rounded-lg px-2.5 text-sm text-on-surface-variant hover:bg-surface-highest disabled:opacity-50"
          >
            ✕
          </button>
        </div>

        {created ? (
          <div className="grid gap-4 overflow-y-auto px-6 py-5">
            <p role="status" className="text-sm font-semibold text-primary">
              <Plural value={createdCount} one={`Created ${countLabel} book`} other={`Created ${countLabel} books`} />
            </p>
            <ul className="grid gap-2">
              {created.map((b) => {
                const badge = formatSeriesLabel(b.series, b.seriesIndex);
                const chLabel = number(b.chapterCount);
                return (
                  <li key={b.id} className="flex items-center justify-between gap-3 rounded-xl bg-surface-low px-4 py-3">
                    <div className="min-w-0">
                      <p className="truncate font-medium">{b.title}</p>
                      <p className="text-xs text-on-surface-variant">
                        <Plural value={b.chapterCount} one={`${chLabel} chapter`} other={`${chLabel} chapters`} />
                        {badge ? ` · ${badge}` : ''}
                      </p>
                    </div>
                    <Link
                      to={`/books/${b.id}`}
                      onClick={onClose}
                      className="inline-flex min-h-9 shrink-0 items-center rounded-lg bg-accent px-3 text-sm font-semibold text-on-primary"
                    >
                      <Trans>Open book</Trans>
                    </Link>
                  </li>
                );
              })}
            </ul>
            <div className="flex justify-end gap-3 pt-2">
              <Link
                to="/"
                onClick={onClose}
                className="inline-flex min-h-9 items-center rounded-lg bg-surface-highest px-4 text-sm hover:bg-surface-low"
              >
                <Trans>All books</Trans>
              </Link>
              <button
                type="button"
                onClick={onClose}
                className="min-h-9 rounded-lg bg-accent px-4 text-sm font-semibold text-on-primary"
              >
                <Trans>Done</Trans>
              </button>
            </div>
          </div>
        ) : (
          <>
            <div className="grid min-h-0 flex-1 gap-4 overflow-y-auto px-6 py-4">
              {hasAudio ? (
                <p role="note" className="rounded-xl border border-primary/30 bg-surface-low px-4 py-2.5 text-sm text-on-surface-variant">
                  <Trans>Audio is not copied to new books. The source book and its audio remain untouched.</Trans>
                </p>
              ) : null}

              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  disabled={busy || usable.length === 0}
                  onClick={handleSuggest}
                  className="inline-flex min-h-9 items-center gap-1.5 rounded-lg border border-surface-highest bg-surface-low px-3 text-sm hover:bg-surface-highest disabled:opacity-50"
                >
                  <Sparkles aria-hidden="true" className="size-4 text-primary" />
                  <Trans>Suggest from title prefixes</Trans>
                </button>
                <button
                  type="button"
                  disabled={busy || usable.length === 0}
                  onClick={handleAdd}
                  className="inline-flex min-h-9 items-center gap-1.5 rounded-lg bg-surface-low px-3 text-sm hover:bg-surface-highest disabled:opacity-50"
                >
                  <Plus aria-hidden="true" className="size-4" />
                  <Trans>Add part</Trans>
                </button>
                {hint ? (
                  <p role="status" className="text-xs text-on-surface-variant">
                    {hint}
                  </p>
                ) : null}
              </div>

              <div className="grid gap-3">
                {parts.map((part, idx) => {
                  const stats = rangeStats(book.chapters, part.startChapterId, part.endChapterId, skipLeaveOut);
                  const rowError = validation.partErrors[part.id];
                  const partNumber = idx + 1;
                  const chCount = number(stats.includedCount);
                  const charCount = number(stats.characterCount);
                  return (
                    <div key={part.id} data-testid={`split-part-${idx}`} className="grid gap-3 rounded-xl border border-surface-highest bg-surface-low/60 p-3.5">
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-xs font-semibold uppercase tracking-wide text-on-surface-variant">
                          <Trans>Part {partNumber}</Trans>
                        </span>
                        <div className="flex items-center gap-2">
                          <span className="text-xs tabular-nums text-on-surface-variant">
                            {stats.valid ? (
                              <>
                                <Plural value={stats.includedCount} one={`${chCount} chapter`} other={`${chCount} chapters`} />
                                {' · '}
                                <Plural value={stats.characterCount} one={`${charCount} char`} other={`${charCount} chars`} />
                              </>
                            ) : (
                              <Trans>Invalid range</Trans>
                            )}
                          </span>
                          <button
                            type="button"
                            disabled={busy || idx === 0}
                            aria-label={t`Move part ${partNumber} up`}
                            onClick={() => setParts((prev) => moveItem(prev, idx, idx - 1))}
                            className="inline-flex size-8 items-center justify-center rounded-md hover:bg-surface-high disabled:opacity-40"
                          >
                            <ArrowUp aria-hidden="true" className="size-4" />
                          </button>
                          <button
                            type="button"
                            disabled={busy || idx === parts.length - 1}
                            aria-label={t`Move part ${partNumber} down`}
                            onClick={() => setParts((prev) => moveItem(prev, idx, idx + 1))}
                            className="inline-flex size-8 items-center justify-center rounded-md hover:bg-surface-high disabled:opacity-40"
                          >
                            <ArrowDown aria-hidden="true" className="size-4" />
                          </button>
                          <button
                            type="button"
                            disabled={busy || parts.length <= 1}
                            aria-label={t`Remove part ${partNumber}`}
                            onClick={() => setParts((prev) => prev.filter((p) => p.id !== part.id))}
                            className="inline-flex size-8 items-center justify-center rounded-md text-error hover:bg-surface-high disabled:opacity-40"
                          >
                            <Trash2 aria-hidden="true" className="size-4" />
                          </button>
                        </div>
                      </div>

                      <div className="grid grid-cols-[minmax(0,2fr)_minmax(0,1.5fr)_7rem] gap-3">
                        <label className="grid gap-1 text-xs text-on-surface-variant">
                          <Trans>Title</Trans>
                          <input
                            aria-label={t`Part ${partNumber} title`}
                            value={part.title}
                            onChange={(e) => updatePart(part.id, { title: e.target.value })}
                            className={field}
                          />
                        </label>
                        <label className="grid gap-1 text-xs text-on-surface-variant">
                          <Trans>Series</Trans>
                          <input
                            aria-label={t`Part ${partNumber} series`}
                            value={part.series}
                            onChange={(e) => updatePart(part.id, { series: e.target.value })}
                            className={field}
                          />
                        </label>
                        <label className="grid gap-1 text-xs text-on-surface-variant">
                          <Trans>Order (#)</Trans>
                          <input
                            aria-label={t`Part ${partNumber} order`}
                            inputMode="decimal"
                            value={part.seriesIndex}
                            onChange={(e) => updatePart(part.id, { seriesIndex: e.target.value })}
                            placeholder="1"
                            className={field}
                          />
                        </label>
                      </div>

                      <div className="grid grid-cols-2 gap-3">
                        <label className="grid gap-1 text-xs text-on-surface-variant">
                          <Trans>Start chapter</Trans>
                          <select
                            aria-label={t`Part ${partNumber} start chapter`}
                            value={part.startChapterId}
                            onChange={(e) => updatePart(part.id, { startChapterId: e.target.value })}
                            className={field}
                          >
                            {usable.map((c, ci) => (
                              <option key={c.id} value={c.id}>
                                {ci + 1}. {c.title}
                              </option>
                            ))}
                          </select>
                        </label>
                        <label className="grid gap-1 text-xs text-on-surface-variant">
                          <Trans>End chapter</Trans>
                          <select
                            aria-label={t`Part ${partNumber} end chapter`}
                            value={part.endChapterId}
                            onChange={(e) => updatePart(part.id, { endChapterId: e.target.value })}
                            className={field}
                          >
                            {usable.map((c, ci) => (
                              <option key={c.id} value={c.id}>
                                {ci + 1}. {c.title}
                              </option>
                            ))}
                          </select>
                        </label>
                      </div>

                      {rowError ? (
                        <p role="alert" className="text-xs text-error">
                          {errorText[rowError]}
                        </p>
                      ) : null}
                    </div>
                  );
                })}
              </div>

              <div className="flex flex-wrap gap-6 pt-1 text-sm">
                <label className="flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={skipLeaveOut}
                    onChange={(e) => setSkipLeaveOut(e.target.checked)}
                    className="size-4 accent-accent"
                  />
                  <Trans>Skip Leave out chapters</Trans>
                </label>
                <label className="flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={addIntroduction}
                    onChange={(e) => setAddIntroduction(e.target.checked)}
                    className="size-4 accent-accent"
                  />
                  <Trans>Add Introduction to each Book</Trans>
                </label>
              </div>

              {error ? (
                <p role="alert" className="text-sm text-error">
                  {error}
                </p>
              ) : null}
            </div>

            <div className="flex shrink-0 items-center justify-end gap-3 border-t border-surface-highest px-6 py-3.5">
              <button
                type="button"
                disabled={busy}
                onClick={onClose}
                className="min-h-9 rounded-lg px-4 text-sm hover:bg-surface-highest disabled:opacity-50"
              >
                <Trans>Cancel</Trans>
              </button>
              <button
                type="button"
                disabled={busy || !validation.valid}
                onClick={() => void handleSubmit()}
                className="min-h-9 rounded-lg bg-accent px-4 text-sm font-semibold text-on-primary disabled:opacity-50"
              >
                {busy ? <Trans>Splitting…</Trans> : <Trans>Split book</Trans>}
              </button>
            </div>
          </>
        )}
      </div>
    </div>
  );
}
