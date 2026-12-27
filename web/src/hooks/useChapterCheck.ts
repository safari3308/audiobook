import { choiceOf, type ChapterChoice } from '../lib/chapterChoice';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { plural } from '@lingui/core/macro';
import { useLingui } from '@lingui/react/macro';
import { ApiError, booksApi, type BookDetail, type ChapterStat, type ScanResult } from '../api/books';
import { buildGroups, buildResult, buildSplit, choose, headingUpTo, openingProposal, rejected, type HeadingRow } from '../lib/chapterCheck';
import { compileNumberPattern, findGaps } from '../lib/chapterGaps';
import { applyDetails, buildFront, chooseDetail, type DetailRow } from '../lib/frontPages';
import { isAnswered, loadChoices, loadOpeningTitle, loadPattern, saveAnswer, saveChoices, saveOpeningTitle, savePattern } from '../lib/checkStorage';

/** The first look waits this long after the Chapter list is there, so the page and the first Chapter go first. */
const CHECK_DELAY = 400;

interface Options {
  bookId: string;
  /** Undefined while the Book is loading. */
  book: BookDetail | undefined;
  chapters: ChapterStat[];
  /** The review is on screen: it always needs a search that fits the Chapters as they are. */
  open: boolean;
  /** Counts the saves of texts: the Chapter list follows them later, the search must not. */
  edits?: number;
  /** Called after the Book's structure changed on the server. */
  onChanged: () => void;
  onError: (message: string) => void;
}

const messageOf = (err: unknown) => (err instanceof Error ? err.message : String(err));

/**
 * The Chapter Check of a Book: looks for headings hidden inside its Chapters, holds what the author chooses in the
 * review, and splits. It lives as long as the Book page, so closing the review loses no choice.
 */
export function useChapterCheck({ bookId, book, chapters: all, open, onChanged, onError, edits = 0 }: Options) {
  const { t } = useLingui();
  const [pattern, setPattern] = useState(() => loadPattern(bookId));
  const [draft, setDraftState] = useState(pattern);
  const [patternError, setPatternError] = useState('');
  const [answered, setAnswered] = useState(() => isAnswered(bookId));
  // The Introduction is not part of the check: it has no Chapter number and is never cut.
  const chapters = useMemo(() => all.filter((c) => c.kind !== 'introduction'), [all]);
  // A search belongs to the Chapters it was made for: a change to their order, titles or lengths makes it stale.
  const sig = useMemo(() => `${edits}|${chapters.map((c) => `${c.id}:${c.paragraphCount}:${c.characterCount}:${c.title}`).join('|')}`, [chapters, edits]);
  const [found, setFound] = useState<{ sig: string; pattern: string; result: ScanResult } | null>(null);
  /** Chapters for which no search should start by itself: it failed, or a split just made them out of date. */
  const [settled, setSettled] = useState<{ sig: string; quiet: boolean } | null>(null);
  /** Counts the changes that failed: each one stopped a search that may be needed. */
  const [failed, setFailed] = useState(0);
  const [searching, setSearching] = useState(false);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState('');
  const [choices, setChoices] = useState(() => loadChoices(bookId).headings);
  const [openingTitle, setOpeningTitleState] = useState(() => loadOpeningTitle(bookId));
  const [openingExcluded, setOpeningExcluded] = useState(() => loadChoices(bookId).openingExcluded);
  const [frontChoices, setFrontChoices] = useState(() => loadChoices(bookId).front);
  useEffect(() => saveChoices(bookId, { headings: choices, openingExcluded, front: frontChoices }), [bookId, choices, openingExcluded, frontChoices]);

  /** The front pages are unfolded until they are applied, and stay as the author left them. */
  const [frontOpen, setFrontOpen] = useState(true);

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
  }, [wanted, open, pattern, sig, failed]);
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
    () => {
      if (!proposal || !first) return null;
      // Unticked, the Chapter keeps its choice, except that one left out is narrated.
      const kept = choiceOf(first) === 'leaveOut' ? 'narrate' : choiceOf(first);
      const choice: ChapterChoice = (openingExcluded ?? proposal.leftOut) ? 'leaveOut' : kept;
      return { title: openingTitle ?? proposal.title, choice, openingPages: proposal.leftOut };
    },
    [proposal, first, openingTitle, openingExcluded]
  );
  const result = useMemo(() => buildResult({ chapters, groups, first: opening, re }), [chapters, groups, opening, re]);
  // A heading about to be split off belongs to the list of headings, so its page is not proposed (the server
  // leaves it out); everything else about the front pages follows the Book as it is now.
  const front = useMemo(() => (book && scan ? buildFront(scan.front, chapters, book, frontChoices) : { pages: [], details: [], offered: 0 }), [book, scan, chapters, frontChoices]);
  const tickPage = (id: string, on: boolean) => setFrontChoices((prev) => ({ ...prev, pages: { ...prev.pages, [id]: on } }));
  const tickDetail = (row: DetailRow, on: boolean) => setFrontChoices((prev) => chooseDetail(prev, front.details, row, on));

  const tick = (keys: string[], on: boolean) => {
    const wanted = new Set(keys);
    setChoices((prev) => choose(prev, rows.filter((r) => wanted.has(r.key)), { ticked: on }));
  };
  /** Ends a heading at a position of its paragraph, whose text is `paragraph`. */
  const endHeading = (row: HeadingRow, paragraph: string, end: number) =>
    setChoices((prev) => choose(prev, [row], { end: headingUpTo(paragraph, row.match.offset, end) }));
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
      // 409: the text is not what the search saw, so what is shown may be wrong.
      if (err instanceof ApiError && err.status === 409) setFound(null);
      setFailed((n) => n + 1);
      return false;
    } finally {
      setBusy(false);
    }
  }

  /** Splits at everything that is ticked, in one step. */
  async function split() {
    const ok = await change(async () => {
      const r = await booksApi.splitBulk(bookId, buildSplit(groups, opening));
      const made = plural(r.created, { one: 'Created # chapter.', other: 'Created # chapters.' });
      const left = plural(r.skipped, { one: '# heading was not split: no text comes before it.', other: '# headings were not split: no text comes before them.' });
      return r.skipped > 0 ? `${made} ${left}` : made;
    });
    if (!ok) return;
    setChoices(rejected);
    setOpeningTitle(null);
    setOpeningExcluded(null);
    // Front pages still on offer keep the notice; the headings left unticked are not offered again.
    if (front.offered === 0) answer();
  }

  /** Saves the ticked details and sets the ticked pages aside. Nothing changes before the author asks. */
  async function applyFront() {
    const meta = book ? applyDetails(book, front.details) : null;
    const pages = front.pages.filter((p) => p.ticked);
    if (!meta && pages.length === 0) return;
    setBusy(true);
    onError('');
    setNotice('');
    try {
      // Details first: when they are refused (too long, too many Contributors), no page is changed either.
      if (meta) await booksApi.updateMetadata(bookId, meta);
      for (const choice of ['leaveOut', 'text'] as const) {
        const ids = pages.filter((p) => p.choice === choice).map((p) => p.id);
        if (ids.length > 0) await booksApi.setFrontPages(bookId, ids, choice);
      }
      setNotice(t`Front pages applied.`);
      setFrontOpen(false);
      if (ticked.length === 0) answer();
    } catch (err) {
      onError(messageOf(err));
    } finally {
      // Also after a failure: the first request may have been saved.
      onChanged();
      setBusy(false);
    }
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
    front, tickPage, tickDetail, applyFront, frontOpen, setFrontOpen,
    /** Front pages the notice offers. */
    offeredFront: answered ? 0 : front.offered,
    /** How many Chapters the notice offers; 0 when there is nothing to say or the author answered already. */
    offered: answered ? 0 : ticked.length,
    dismiss: answer,
    /** Changes with the Chapters; text loaded before that is out of date. */
    version: sig,
  };
}
