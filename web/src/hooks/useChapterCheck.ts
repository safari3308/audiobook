import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { plural } from '@lingui/core/macro';
import { useLingui } from '@lingui/react/macro';
import { ApiError, booksApi, type BookDetail, type ChapterStat, type ScanResult } from '../api/books';
import { buildGroups, buildResult, buildSplit, headingUpTo, openingProposal, type Choice, type HeadingRow } from '../lib/chapterCheck';
import { compileNumberPattern, findGaps } from '../lib/chapterGaps';
import { isAnswered, loadOpeningTitle, loadPattern, saveAnswer, saveOpeningTitle, savePattern } from '../lib/checkStorage';

const NO_CHOICES: ReadonlyMap<string, Choice> = new Map();
/** The first look waits this long after the Chapter list is there, so the page and the first Chapter go first. */
const CHECK_DELAY = 400;

interface Options {
  bookId: string;
  /** Undefined while the Book is loading. */
  book: BookDetail | undefined;
  chapters: ChapterStat[];
  /** The review is on screen: it always needs a search that fits the Chapters as they are. */
  open: boolean;
  /** Called after the Book's structure changed on the server. */
  onChanged: () => void;
  onError: (message: string) => void;
}

const messageOf = (err: unknown) => (err instanceof Error ? err.message : String(err));

/**
 * The Chapter Check of a Book: looks for headings hidden inside its Chapters, holds what the author chooses in the
 * review, and splits. It lives as long as the Book page, so closing the review loses no choice.
 */
export function useChapterCheck({ bookId, book, chapters, open, onChanged, onError }: Options) {
  const { t } = useLingui();
  const [pattern, setPattern] = useState(() => loadPattern(bookId));
  const [draft, setDraftState] = useState(pattern);
  const [patternError, setPatternError] = useState('');
  const [answered, setAnswered] = useState(() => isAnswered(bookId));
  // A search belongs to the Chapters it was made for: a change to their order, titles or lengths makes it stale.
  const sig = useMemo(() => chapters.map((c) => `${c.id}:${c.paragraphCount}:${c.characterCount}:${c.title}`).join('|'), [chapters]);
  const [found, setFound] = useState<{ sig: string; pattern: string; result: ScanResult } | null>(null);
  /** Chapters for which no search should start by itself: it failed, or a split just made them out of date. */
  const [settled, setSettled] = useState<{ sig: string; quiet: boolean } | null>(null);
  const [searching, setSearching] = useState(false);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState('');
  const [choices, setChoices] = useState(NO_CHOICES);
  const [openingTitle, setOpeningTitleState] = useState(() => loadOpeningTitle(bookId));
  const [openingExcluded, setOpeningExcluded] = useState<boolean | null>(null);

  const re = useMemo(() => compileNumberPattern(pattern), [pattern]);
  const gaps = useMemo(() => findGaps(chapters, re), [chapters, re]);
  const scan = found && found.sig === sig && found.pattern === pattern ? found.result : null;

  const running = useRef<AbortController | null>(null);
  const search = useCallback(
    // "check" is the first look, which never speaks up; "open" and "typed" are for the review.
    async (wanted: string, why: 'check' | 'open' | 'typed') => {
      running.current?.abort();
      const mine = new AbortController();
      running.current = mine;
      setSearching(true);
      try {
        const result = await booksApi.scan(bookId, wanted, mine.signal);
        if (mine.signal.aborted) return;
        setFound({ sig, pattern: wanted, result });
        setPattern(wanted);
        setPatternError('');
        if (why === 'typed') savePattern(bookId, wanted);
      } catch (err) {
        if (mine.signal.aborted) return;
        setSettled({ sig, quiet: why === 'check' });
        if (why === 'check') return;
        if (err instanceof ApiError && err.status === 400) setPatternError(err.message);
        else onError(messageOf(err));
      } finally {
        if (running.current === mine) {
          running.current = null;
          setSearching(false);
        }
      }
    },
    [bookId, sig, onError]
  );

  const wanted = chapters.length > 0 && scan === null && (open || !answered) && !(settled?.sig === sig && !(open && settled.quiet));
  const latest = useRef(search);
  useEffect(() => {
    latest.current = search;
  });
  useEffect(() => {
    if (!wanted) return;
    const timer = window.setTimeout(() => void latest.current(pattern, open ? 'open' : 'check'), open ? 0 : CHECK_DELAY);
    return () => window.clearTimeout(timer);
  }, [wanted, open, pattern, sig]);
  useEffect(() => () => running.current?.abort(), []);

  const setDraft = (value: string) => {
    setDraftState(value);
    setPatternError('');
  };
  /** Searches with the typed pattern. A bad one is explained and changes nothing. */
  const runSearch = () => {
    if (!compileNumberPattern(draft)) {
      setPatternError(t`Invalid pattern`);
      return;
    }
    setNotice('');
    onError('');
    void search(draft, 'typed');
  };

  const groups = useMemo(() => (scan ? buildGroups(scan, chapters, choices) : []), [scan, chapters, choices]);
  const rows = useMemo(() => groups.flatMap((g) => g.rows), [groups]);
  const ticked = useMemo(() => rows.filter((r) => r.ticked), [rows]);
  const first = chapters[0] as ChapterStat | undefined;
  const proposal = useMemo(() => {
    if (!book || !scan) return null;
    return openingProposal({ book, first, opens: scan.first.heading, numbers: ticked.filter((r) => r.chapterId === first?.id).map((r) => r.match.number), re });
  }, [book, scan, first, ticked, re]);
  const opening = useMemo(
    () => (proposal ? { title: openingTitle ?? proposal.title, excluded: openingExcluded ?? proposal.excluded, openingPages: proposal.excluded } : null),
    [proposal, openingTitle, openingExcluded]
  );
  const result = useMemo(() => buildResult({ chapters, groups, first: opening, re }), [chapters, groups, opening, re]);

  const choose = (changes: { key: string; choice: Choice }[]) =>
    setChoices((prev) => {
      const next = new Map(prev);
      for (const { key, choice } of changes) next.set(key, { ...next.get(key), ...choice });
      return next;
    });
  const tick = (keys: string[], on: boolean) => choose(keys.map((key) => ({ key, choice: { ticked: on } })));
  /** Ends a heading at a position of its paragraph, whose text is `paragraph`. */
  const endHeading = (row: HeadingRow, paragraph: string, end: number) => choose([{ key: row.key, choice: headingUpTo(paragraph, row.match.offset, end) }]);
  const setOpeningTitle = (title: string | null) => {
    setOpeningTitleState(title);
    saveOpeningTitle(bookId, title);
  };

  const answer = () => {
    setAnswered(true);
    saveAnswer(bookId);
  };

  async function change(action: () => Promise<string>) {
    running.current?.abort();
    setBusy(true);
    onError('');
    setNotice('');
    try {
      const done = await action();
      // These Chapters are gone; the search starts again when the new ones are loaded.
      setFound(null);
      setSettled({ sig, quiet: false });
      setNotice(done);
      onChanged();
      return true;
    } catch (err) {
      onError(messageOf(err));
      return false;
    } finally {
      setBusy(false);
    }
  }

  /** Splits at everything that is ticked, in one step. */
  async function split() {
    const ok = await change(async () => {
      const r = await booksApi.splitBulk(bookId, buildSplit(groups, opening));
      return plural(r.created, { one: 'Created # chapter.', other: 'Created # chapters.' });
    });
    if (!ok) return;
    setChoices(NO_CHOICES);
    setOpeningTitle(null);
    setOpeningExcluded(null);
    answer();
  }

  const undo = () =>
    change(async () => {
      const r = await booksApi.undoSplit(bookId);
      return r.skipped > 0
        ? t`Restored ${r.restored} chapters; ${r.skipped} had changed since and were left alone.`
        : t`Restored the chapters from before the last split.`;
    });

  return {
    gaps, groups, rows, ticked, result, opening,
    draft, setDraft, patternError, runSearch,
    /** True until the first answer for the Chapters as they are now, and during every later search. */
    searching: searching || (open && wanted),
    searched: scan !== null,
    busy, notice, tick, endHeading, setOpeningTitle, setOpeningExcluded, split, undo,
    /** How many Chapters the notice offers; 0 when there is nothing to say or the author answered already. */
    offered: answered || !scan ? 0 : scan.chapters.reduce((n, c) => n + c.matches.filter((m) => m.ticked).length, 0),
    dismiss: answer,
    /** Changes with the Chapters; text loaded before that is out of date. */
    version: sig,
  };
}
