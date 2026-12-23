import { useEffect, useRef, useState } from 'react';
import { ArrowLeft } from 'lucide-react';
import { plural } from '@lingui/core/macro';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import type { useReflow } from '../hooks/useReflow';
import { useNumber } from '../hooks/useNumber';
import { applied, breaksOf, isTicked } from '../lib/reflow';
import { ConfirmDialog } from './ConfirmDialog';
import { ReflowList } from './ReflowList';
import { ReflowPreview } from './ReflowPreview';

interface Props {
  bookId: string;
  reflow: ReturnType<typeof useReflow>;
  titleOf: (chapterId: string) => string;
  hasAudio: (chapterId: string) => boolean;
  /** True when the last Reflow can still be undone. */
  canUndo: boolean;
  /** Why nothing can be reflowed or undone now; empty when it can. */
  blocked: string;
  /** Asks at once whether to undo: the page was opened for that. */
  askUndo: boolean;
  onAsked: () => void;
  onClose: () => void;
}

/**
 * The preview of a Reflow. Buttons that cannot be used now keep their place and the focus (aria-disabled), so a
 * command never drops the focus.
 */
export function Reflow({ bookId, reflow, titleOf, hasAudio, canUndo, blocked, askUndo, onAsked, onClose }: Props) {
  const { t } = useLingui();
  const number = useNumber();
  const root = useRef<HTMLElement>(null);
  useEffect(() => root.current?.focus({ preventScroll: true }), []);
  // A command takes its button's text or the whole list away: the focus stays in the page.
  useEffect(() => {
    if (!reflow.busy && document.activeElement === document.body) root.current?.focus({ preventScroll: true });
  }, [reflow.busy, reflow.chapters, canUndo]);

  const [confirm, setConfirm] = useState<'apply' | 'undo' | null>(null);
  const [picked, setPicked] = useState('');
  const chapters = reflow.chapters ?? [];
  const chosen = chapters.find((c) => c.chapter === picked) ?? chapters[0];
  const choices = applied(reflow.choices, chapters, hasAudio);
  const total = choices.length;
  const withAudio = chapters.filter((c) => hasAudio(c.chapter)).length;
  const tickedAudio = choices.filter((c) => hasAudio(c.chapter)).length;

  const long = chapters.reduce((n, c) => n + c.long, 0);
  const made = number(long + chapters.reduce((n, c) => n + breaksOf(reflow.choices, c).length, 0));
  const longText = plural(long, { one: '# long paragraph', other: '# long paragraphs' });
  const chapterText = plural(chapters.length, { one: '# chapter', other: '# chapters' });

  // A Chapter can be ticked and have every break taken out.
  const anyTicked = chapters.some((c) => isTicked(reflow.choices, c, hasAudio(c.chapter)));
  const none = anyTicked ? t`Keep at least one break to reflow.` : t`Tick at least one chapter to reflow.`;
  const why = blocked || (reflow.busy ? t`Working…` : reflow.loading ? t`Loading…` : reflow.error ? reflow.error : total === 0 ? none : '');
  const cannotUndo = blocked !== '' || reflow.busy;
  // Opened for Undo: asked only when it can run, so that confirming does something.
  useEffect(() => {
    if (!askUndo) return;
    onAsked();
    if (!cannotUndo) setConfirm('undo');
  }, [askUndo, onAsked, cannotUndo]);
  // With nothing to reflow, as after the command, only the reason that holds Undo is left to say.
  const nothing = reflow.chapters?.length === 0;

  return (
    <section
      ref={root}
      tabIndex={-1}
      aria-label={t`Reflow long paragraphs`}
      onKeyDown={(e) => {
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
          <Trans>Reflow long paragraphs</Trans>
        </h2>
        <p role="status" className="min-w-0 flex-1 text-sm text-on-surface-variant">
          {reflow.notice ? <span>{reflow.notice} </span> : null}
          {reflow.dropped > 0 ? (
            <span>
              <Plural value={reflow.dropped} one="The text of # chapter changed, so the choices made there were dropped." other="The text of # chapters changed, so the choices made there were dropped." />{' '}
            </span>
          ) : null}
          {chapters.length > 0 ? (
            <span>
              <Plural value={long} one={`${longText} in ${chapterText} becomes ${made}`} other={`${longText} in ${chapterText} become ${made}`} />
            </span>
          ) : null}
        </p>
        {canUndo ? (
          <button
            type="button"
            aria-disabled={cannotUndo}
            aria-describedby={cannotUndo ? 'reflow-reason' : undefined}
            onClick={() => !cannotUndo && setConfirm('undo')}
            className="min-h-9 rounded-lg px-3 text-sm text-primary hover:bg-surface-high aria-disabled:opacity-50"
          >
            <Trans>Undo reflow</Trans>
          </button>
        ) : null}
      </header>

      {reflow.error ? (
        <div role="alert" className="flex shrink-0 items-center gap-3 px-4 py-2 text-sm text-error">
          <p className="min-w-0">
            <Trans>The preview could not be loaded: {reflow.error}</Trans>
          </p>
          <button type="button" onClick={reflow.retry} className="min-h-8 shrink-0 rounded-lg bg-surface-high px-3 text-primary hover:bg-surface-highest">
            <Trans>Try again</Trans>
          </button>
        </div>
      ) : null}

      {chapters.length > 0 && chosen ? (
        <div className="grid min-h-0 flex-1 grid-cols-[minmax(0,2fr)_minmax(0,3fr)] grid-rows-[minmax(0,1fr)]">
          <div className="flex min-h-0 flex-col border-r border-surface-high">
            <h3 className="shrink-0 px-4 py-2 text-xs font-semibold text-on-surface-variant">
              <Trans>Chapters that change</Trans>
            </h3>
            <ReflowList chapters={chapters} choices={reflow.choices} titleOf={titleOf} hasAudio={hasAudio} active={chosen.chapter} onActive={setPicked} onTick={reflow.tick} />
          </div>
          <div className="flex min-h-0 flex-col">
            <h3 className="shrink-0 truncate px-4 py-2 text-xs font-semibold text-on-surface-variant">{titleOf(chosen.chapter)}</h3>
            <ReflowPreview
              bookId={bookId}
              chapter={chosen}
              removed={reflow.choices[chosen.chapter]?.removed ?? NONE}
              onToggle={(at) => reflow.toggle(chosen, at)}
              onStale={reflow.retry}
            />
          </div>
        </div>
      ) : (
        <p className="min-h-0 flex-1 px-4 py-4 text-sm text-on-surface-variant">
          {reflow.chapters ? <Trans>No paragraph is long.</Trans> : reflow.loading ? <Trans>Loading…</Trans> : null}
        </p>
      )}

      <footer className="flex shrink-0 flex-wrap items-center gap-x-4 gap-y-1 border-t border-surface-high px-4 py-2 text-sm">
        {withAudio > 0 ? (
          <p className="text-on-surface-variant">
            <Plural
              value={withAudio}
              one="# chapter has audio and starts unticked: a new paragraph adds a pause, so its audio would become outdated."
              other="# chapters have audio and start unticked: a new paragraph adds a pause, so their audio would become outdated."
            />
          </p>
        ) : null}
        <div className="ml-auto flex items-center gap-3">
          {why && (!nothing || (canUndo && cannotUndo)) ? (
            <p id="reflow-reason" className="text-on-surface-variant">
              {why}
            </p>
          ) : null}
          {nothing ? null : (
            <button
              type="button"
              aria-disabled={why !== ''}
              aria-describedby={why ? 'reflow-reason' : undefined}
              onClick={() => why === '' && setConfirm('apply')}
              className="min-h-9 rounded-lg bg-accent px-4 font-semibold text-on-primary aria-disabled:opacity-50"
            >
              <Plural value={total} _0="Reflow" one="Reflow # chapter" other="Reflow # chapters" />
            </button>
          )}
        </div>
      </footer>

      {confirm === 'apply' ? (
        <ConfirmDialog
          title={plural(total, { one: 'Reflow # chapter?', other: 'Reflow # chapters?' })}
          confirmLabel={t`Reflow`}
          onCancel={() => setConfirm(null)}
          onConfirm={() => {
            setConfirm(null);
            if (why === '') void reflow.apply();
          }}
        >
          <Trans>Only paragraph breaks are added; no word changes. You can undo the last reflow afterwards.</Trans>
          {canUndo ? (
            <>
              {' '}
              <Trans>The reflow before this one can then no longer be undone.</Trans>
            </>
          ) : null}
          {tickedAudio > 0 ? (
            <>
              {' '}
              <Plural value={tickedAudio} one="The audio of # chapter becomes outdated." other="The audio of # chapters becomes outdated." />
            </>
          ) : null}
        </ConfirmDialog>
      ) : null}
      {confirm === 'undo' ? (
        <ConfirmDialog
          title={t`Undo the last reflow?`}
          confirmLabel={t`Undo`}
          onCancel={() => setConfirm(null)}
          onConfirm={() => {
            setConfirm(null);
            if (!cannotUndo) void reflow.undo();
          }}
        >
          <Trans>The paragraphs are as they were before it. A chapter that was edited, split, merged, deleted or narrated again since is left alone.</Trans>
        </ConfirmDialog>
      ) : null}
    </section>
  );
}

const NONE: number[] = [];
