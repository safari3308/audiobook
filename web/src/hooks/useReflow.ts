import { useEffect, useMemo, useRef, useState } from 'react';
import { plural } from '@lingui/core/macro';
import { useLingui } from '@lingui/react/macro';
import { booksApi, type ChapterStat, type ReflowChapter } from '../api/books';
import { applied, loadReflowChoices, reconcile, saveReflowChoices, tickChapter, toggleBreak, type Choices } from '../lib/reflow';

interface Options {
  bookId: string;
  chapters: ChapterStat[];
  /** The preview is on screen; only then is it asked for. */
  open: boolean;
  /** The Chapter the command was started on; empty for the whole Book. */
  scope: string;
  /** Counts the saves of texts, which the Chapter list follows later. */
  edits: number;
  hasAudio: (chapterId: string) => boolean;
  /** Puts typed text on the server; false when that failed, which the page then says. */
  save: () => Promise<boolean>;
  /** Called after texts may have changed on the server. */
  onChanged: () => void;
  onError: (message: string) => void;
}

const messageOf = (err: unknown) => (err instanceof Error ? err.message : String(err));

/** The Reflow preview of a Book (spec 021): what would change, what the author chose, the command and its undo. */
export function useReflow({ bookId, chapters, open, scope, edits, hasAudio, save, onChanged, onError }: Options) {
  const { t } = useLingui();
  const [choices, setChoices] = useState<Choices>(() => loadReflowChoices(bookId));
  const kept = useRef(choices);
  useEffect(() => {
    kept.current = choices;
    saveReflowChoices(bookId, choices);
  }, [bookId, choices]);

  /** Counts the commands run and the retries: each asks for the preview again. */
  const [round, setRound] = useState(0);
  const sig = useMemo(() => `${edits}|${chapters.map((c) => `${c.id}:${c.paragraphCount}:${c.characterCount}`).join('|')}`, [chapters, edits]);
  const wanted = `${scope}|${round}|${sig}`;
  const [found, setFound] = useState<{ key: string; scope: string; chapters: ReflowChapter[] } | null>(null);
  const [failure, setFailure] = useState<{ key: string; message: string } | null>(null);
  const [dropped, setDropped] = useState(0);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState('');

  useEffect(() => {
    if (!open) return;
    const abort = new AbortController();
    booksApi.previewReflow(bookId, scope ? [scope] : [], abort.signal).then(
      (r) => {
        if (abort.signal.aborted) return;
        const checked = reconcile(kept.current, r.chapters, (id) => scope === '' || id === scope);
        if (checked.dropped > 0) {
          kept.current = checked.choices;
          setChoices(checked.choices);
          setDropped(checked.dropped);
        }
        setFound({ key: wanted, scope, chapters: r.chapters });
        setFailure(null);
      },
      (err: unknown) => {
        if (!abort.signal.aborted) setFailure({ key: wanted, message: messageOf(err) });
      }
    );
    return () => abort.abort();
  }, [bookId, open, scope, wanted]);

  // What was said about an earlier visit is over at the next one, also what a command said after the page was left.
  const was = useRef(open);
  useEffect(() => {
    if (!was.current && open) {
      setNotice('');
      setDropped(0);
    }
    was.current = open;
  }, [open]);

  const shown = found && found.scope === scope ? found.chapters : null;
  const loading = open && found?.key !== wanted && failure?.key !== wanted;
  const error = failure?.key === wanted ? failure.message : '';

  async function run(action: () => Promise<string>) {
    setBusy(true);
    onError('');
    setNotice('');
    setDropped(0);
    try {
      if (!(await save())) return;
      try {
        setNotice(await action());
      } catch (err) {
        onError(messageOf(err));
      }
      // Also after a failure: the server may have done it and the answer was lost.
      setRound((n) => n + 1);
      onChanged();
    } finally {
      setBusy(false);
    }
  }

  const apply = () =>
    run(async () => {
      const r = await booksApi.reflow(bookId, applied(choices, shown ?? [], hasAudio));
      // The choices were for the texts as they were.
      const rest = scope ? Object.fromEntries(Object.entries(kept.current).filter(([id]) => id !== scope)) : {};
      kept.current = rest;
      setChoices(rest);
      setFound(null);
      return plural(r.changed, { one: 'Reflowed # chapter.', other: 'Reflowed # chapters.' });
    });

  const undo = () =>
    run(async () => {
      const r = await booksApi.undoReflow(bookId);
      const back = plural(r.restored, { one: 'Restored # chapter.', other: 'Restored # chapters.' });
      const left = plural(r.skipped, { one: '# chapter had changed since and was left alone.', other: '# chapters had changed since and were left alone.' });
      return r.skipped > 0 ? t`${back} ${left}` : back;
    });

  return {
    chapters: shown,
    choices,
    loading,
    error,
    retry: () => setRound((n) => n + 1),
    busy,
    notice,
    dropped,
    tick: (chapter: ReflowChapter, on: boolean) => setChoices((prev) => tickChapter(prev, chapter, on)),
    toggle: (chapter: ReflowChapter, at: number) => setChoices((prev) => toggleBreak(prev, chapter, at)),
    apply,
    undo,
  };
}
