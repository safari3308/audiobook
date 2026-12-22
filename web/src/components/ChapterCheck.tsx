import { useEffect, useRef, useState } from 'react';
import { ArrowLeft } from 'lucide-react';
import { plural } from '@lingui/core/macro';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import type { useChapterCheck } from '../hooks/useChapterCheck';
import { useNumber } from '../hooks/useNumber';
import { useParagraphText } from '../hooks/useParagraphText';
import { ConfirmDialog } from './ConfirmDialog';
import { FrontPages } from './FrontPages';
import { HeadingList, groupKey } from './HeadingList';
import { HeadingPlace } from './HeadingPlace';
import { ResultList } from './ResultList';

interface Props {
  bookId: string;
  check: ReturnType<typeof useChapterCheck>;
  /** The Chapter whose headings to start at; empty for the first suggestion. */
  startAt: string;
  /** True when the last split can still be undone. */
  canUndo: boolean;
  /** Why nothing can be split or undone now; empty when it can. */
  blocked: string;
  /** A paragraph editor is open behind the review. */
  editing: boolean;
  /** How many of the Chapters to split have audio. */
  withAudio: number;
  onClose: () => void;
}

/**
 * The review of the Chapter Check: what was found, which of it to use, and what the Chapters look like afterwards.
 * Buttons that cannot be used now keep their place and the focus (aria-disabled), so a split never drops the focus.
 */
export function ChapterCheck({ bookId, check, startAt, canUndo, blocked, editing, withAudio, onClose }: Props) {
  const { t } = useLingui();
  const number = useNumber();
  const [confirm, setConfirm] = useState<'split' | 'undo' | null>(null);
  const root = useRef<HTMLElement>(null);
  useEffect(() => root.current?.focus({ preventScroll: true }), []);

  // The active row: its place is shown in the text. It starts at the first suggestion.
  const [picked, setPicked] = useState<string | null>(null);
  const { groups, rows, ticked } = check;
  const start = (startAt && rows.find((r) => r.chapterId === startAt && r.ticked)) || ticked[0] || rows[0];
  const known = picked !== null && (rows.some((r) => r.key === picked) || groups.some((g) => groupKey(g) === picked));
  const active = known ? picked : (start?.key ?? '');
  const row = rows.find((r) => r.key === active);
  const place = useParagraphText(bookId, row?.chapterId, row?.match.paragraph ?? 0, check.version);

  const hasFront = check.front.pages.length > 0 || check.front.details.length > 0;
  // Undoing takes its button away, and applying can take the front pages: the focus stays in the review
  // instead of on the page.
  useEffect(() => {
    if (!check.busy && document.activeElement === document.body) root.current?.focus({ preventScroll: true });
  }, [check.busy, canUndo, hasFront]);

  const total = ticked.length;
  const titled = !check.opening || check.opening.title.trim() !== '';
  const why = blocked || (check.busy ? t`Working…` : check.searching ? t`Searching…` : total === 0 ? t`Tick at least one heading to split.` : titled ? '' : t`Give the first chapter a title.`);
  const cannotUndo = blocked !== '' || check.busy;
  const foundCount = number(rows.length);
  const tickedCount = number(total);

  return (
    <section
      ref={root}
      tabIndex={-1}
      aria-label={t`Chapter numbers`}
      data-chapter-check=""
      onKeyDown={(e) => {
        // Only from inside the review: Escape elsewhere belongs to what is there. A dialog keeps its own.
        if (e.key !== 'Escape' || e.defaultPrevented || e.nativeEvent.isComposing) return;
        e.preventDefault();
        onClose();
      }}
      className="flex min-w-0 flex-1 flex-col outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-primary"
    >
      <header className="flex shrink-0 flex-wrap items-center gap-x-4 gap-y-2 border-b border-surface-high px-4 py-2">
        <button type="button" onClick={onClose} className="flex min-h-9 items-center gap-1.5 rounded-lg px-2 text-sm hover:bg-surface-high">
          <ArrowLeft aria-hidden="true" className="size-4" />
          <Trans>Back</Trans>
        </button>
        <h2 className="text-sm font-semibold">
          <Trans>Chapter numbers</Trans>
        </h2>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (!check.searching && !check.busy) check.runSearch();
          }}
          className="flex min-w-96 flex-1 items-center gap-2"
        >
          <input
            aria-label={t`Chapter number pattern`}
            aria-invalid={check.patternError !== ''}
            aria-describedby={check.patternError ? 'pattern-error' : undefined}
            value={check.draft}
            onChange={(e) => check.setDraft(e.target.value)}
            spellCheck={false}
            className="min-h-9 min-w-52 flex-1 rounded-lg bg-surface-high px-3 font-mono text-sm"
          />
          <button type="submit" aria-disabled={check.searching || check.busy} className="min-h-9 shrink-0 rounded-lg bg-surface-high px-4 text-sm hover:bg-surface-highest aria-disabled:opacity-50">
            <Trans>Search</Trans>
          </button>
          {check.patternError ? (
            <span id="pattern-error" role="alert" className="min-w-0 text-sm text-error">
              {check.patternError}
            </span>
          ) : null}
        </form>
        <p role="status" className="text-sm text-on-surface-variant">
          {check.notice ? <>{check.notice} </> : null}
          {check.searching ? <Trans>Searching…</Trans> : check.searched ? <Trans>Found {foundCount}, {tickedCount} selected</Trans> : null}
        </p>
        {canUndo ? (
          <button
            type="button"
            aria-disabled={cannotUndo}
            aria-describedby={cannotUndo ? 'split-reason' : undefined}
            onClick={() => !cannotUndo && setConfirm('undo')}
            className="min-h-9 rounded-lg px-3 text-sm text-primary hover:bg-surface-high aria-disabled:opacity-50"
          >
            <Trans>Undo last split</Trans>
          </button>
        ) : null}
      </header>

      {/* One scroll area: the front pages take the height they need, and the headings below keep theirs. */}
      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
        {hasFront ? (
          <FrontPages
            front={check.front}
            open={check.frontOpen}
            onToggle={() => check.setFrontOpen(!check.frontOpen)}
            onTickPage={check.tickPage}
            onTickDetail={check.tickDetail}
            blocked={editing ? t`A paragraph is still being edited. Go back and save or cancel it first.` : check.busy ? t`Working…` : ''}
            onApply={() => void check.applyFront()}
          />
        ) : null}

        <div className="grid min-h-0 flex-[1_0_26rem] grid-cols-[minmax(0,3fr)_minmax(0,2fr)] grid-rows-[minmax(0,1fr)]">
          <div className="flex min-h-0 flex-col border-r border-surface-high">
            <h3 className="shrink-0 px-4 py-2 text-xs font-semibold text-on-surface-variant">
              <Trans>Headings found</Trans>
            </h3>
            {rows.length > 0 ? (
              <HeadingList groups={groups} active={active} onActive={setPicked} onTick={check.tick} />
            ) : (
              <p className="flex-1 px-4 py-2 text-sm text-on-surface-variant">
                {check.searched ? <Trans>No headings found inside the chapters.</Trans> : check.searching ? <Trans>Searching…</Trans> : null}
              </p>
            )}
            {rows.length > 0 ? (
              <HeadingPlace
                key={active}
                row={row}
                text={place.text}
                error={place.error}
                onEnd={(end) => row && place.text !== null && check.endHeading(row, place.text, end)}
              />
            ) : null}
          </div>
          <div className="flex min-h-0 flex-col">
            <h3 className="shrink-0 px-4 py-2 text-xs font-semibold text-on-surface-variant">
              <Trans>Result</Trans>
            </h3>
            {check.opening ? (
              <div className="mx-4 mb-2 grid shrink-0 gap-2 rounded-lg bg-surface-low p-3 text-sm">
                <p className="text-on-surface-variant">
                  <Trans>The text before the first new chapter stays in the first chapter.</Trans>
                </p>
                <div className="flex flex-wrap items-center gap-3">
                  <input
                    aria-label={t`Title of the first chapter`}
                    value={check.opening.title}
                    onChange={(e) => check.setOpeningTitle(e.target.value)}
                    className="min-h-9 min-w-40 flex-1 rounded-lg bg-surface-high px-3"
                  />
                  <label className="flex min-h-9 items-center gap-2">
                    <input type="checkbox" checked={check.opening.excluded} onChange={(e) => check.setOpeningExcluded(e.target.checked)} className="size-4 accent-accent" />
                    <Trans>Exclude from narration</Trans>
                  </label>
                </div>
              </div>
            ) : null}
            <ResultList rows={check.result.rows} problems={check.result.problems} excluded={check.result.excluded} />
          </div>
      </div>
      </div>

      <footer className="flex shrink-0 flex-wrap items-center gap-x-4 gap-y-1 border-t border-surface-high px-4 py-2 text-sm">
        <p>
          <Plural value={total} _0="Creates no new chapters" one="Creates # new chapter" other="Creates # new chapters" />
        </p>
        {withAudio > 0 ? (
          <p className="text-on-surface-variant">
            <Plural value={withAudio} one="The audio of # chapter becomes outdated." other="The audio of # chapters becomes outdated." />
          </p>
        ) : null}
        <div className="ml-auto flex items-center gap-3">
          {why ? (
            <p id="split-reason" className="text-on-surface-variant">
              {why}
            </p>
          ) : null}
          <button
            type="button"
            aria-disabled={why !== ''}
            aria-describedby={why ? 'split-reason' : undefined}
            onClick={() => why === '' && setConfirm('split')}
            className="min-h-9 rounded-lg bg-accent px-4 font-semibold text-on-primary aria-disabled:opacity-50"
          >
            <Plural value={total} _0="Split" one="Split # chapter" other="Split # chapters" />
          </button>
        </div>
      </footer>

      {confirm === 'split' ? (
        <ConfirmDialog
          title={plural(total, { one: 'Create # new chapter?', other: 'Create # new chapters?' })}
          confirmLabel={t`Split`}
          onCancel={() => setConfirm(null)}
          onConfirm={() => {
            setConfirm(null);
            if (why === '') void check.split();
          }}
        >
          <Trans>No text is lost. You can undo the last split afterwards.</Trans>
        </ConfirmDialog>
      ) : null}
      {confirm === 'undo' ? (
        <ConfirmDialog
          title={t`Undo the last split?`}
          confirmLabel={t`Undo`}
          onCancel={() => setConfirm(null)}
          onConfirm={() => {
            setConfirm(null);
            if (!cannotUndo) void check.undo();
          }}
        >
          <Trans>The chapters it created are removed together with their audio, and the split chapters get their old text back. Where the text changed since the split, the chapters stay as they are.</Trans>
        </ConfirmDialog>
      ) : null}
    </section>
  );
}
