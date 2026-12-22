import { useCallback, useMemo, useState } from 'react';
import { plural } from '@lingui/core/macro';
import { useLingui } from '@lingui/react/macro';
import { booksApi, type ChapterStat } from '../api/books';
import {
  DEFAULT_NUMBER_PATTERN,
  buildPreview,
  compileNumberPattern,
  findGaps,
  type PreviewItem,
  type ScanMatch,
} from '../lib/chapterGaps';

const storageKey = (bookId: string) => `audiobook.numberPattern.${bookId}`;

function loadPattern(bookId: string): string {
  try {
    return localStorage.getItem(storageKey(bookId)) ?? DEFAULT_NUMBER_PATTERN;
  } catch {
    return DEFAULT_NUMBER_PATTERN;
  }
}

interface Options {
  bookId: string;
  chapters: ChapterStat[];
  /** Called after the book's structure changed on the server. */
  onChanged: () => void;
  onError: (message: string) => void;
  /** The list shows only Chapters next to a jump. It is one of the list's filters, so the caller owns it. */
  onlyGaps: boolean;
  setOnlyGaps: (on: boolean) => void;
}

/** Finds jumps in chapter numbers, scans for the headings hidden inside chapters, and splits them. */
export function useGapReview({ bookId, chapters, onChanged, onError, onlyGaps, setOnlyGaps }: Options) {
  const { t } = useLingui();
  const [pattern, setPatternState] = useState(() => loadPattern(bookId));
  // A scan belongs to the chapter structure it was made for: any change to the chapters or their
  // paragraph counts makes its paragraph indexes stale.
  const sig = useMemo(() => chapters.map((c) => `${c.id}:${c.paragraphCount}`).join('|'), [chapters]);
  const [scanned, setScanned] = useState<{ sig: string; matches: Map<string, ScanMatch[]> } | null>(null);
  const scan = scanned && scanned.sig === sig ? scanned.matches : null;
  const setScan = (matches: Map<string, ScanMatch[]> | null) => setScanned(matches ? { sig, matches } : null);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState('');

  const re = useMemo(() => compileNumberPattern(pattern), [pattern]);
  const gaps = useMemo(() => findGaps(chapters, re), [chapters, re]);
  const preview: PreviewItem[] = useMemo(() => (scan ? buildPreview(chapters, gaps, scan) : []), [chapters, gaps, scan]);

  const setPattern = (value: string) => {
    setPatternState(value);
    setScan(null);
    setNotice('');
    try {
      localStorage.setItem(storageKey(bookId), value);
    } catch {
      // a blocked storage only loses the remembered pattern
    }
  };

  const guard = useCallback(
    async (action: () => Promise<void>) => {
      setBusy(true);
      onError('');
      try {
        await action();
      } catch (err) {
        onError(err instanceof Error ? err.message : String(err));
      } finally {
        setBusy(false);
      }
    },
    [onError],
  );

  const runScan = () =>
    guard(async () => {
      setNotice('');
      const r = await booksApi.scan(bookId, pattern);
      setScan(new Map(r.chapters.map((c) => [c.id, c.matches])));
    });

  const created = (n: number, skipped: number) => {
    const base = plural(n, { one: 'Created # chapter', other: 'Created # chapters' });
    return skipped > 0 ? `${base}, ${t`skipped ${skipped}`}.` : `${base}.`;
  };

  /** Splits every previewed chapter in one step; the server keeps a snapshot for "undo". */
  const apply = (items: PreviewItem[]) =>
    guard(async () => {
      const r = await booksApi.splitBulk(bookId, items.map((i) => ({ chapter: i.id, paragraphs: i.cuts })));
      setScan(null);
      setNotice(created(r.created, r.skipped));
      onChanged();
    });

  /** Splits one chapter with the ordinary split, which leaves the last bulk split's snapshot alone. */
  const applyOne = (item: PreviewItem) =>
    guard(async () => {
      const r = await booksApi.splitMany(bookId, item.id, item.cuts);
      setScan(null);
      setNotice(created(r.created.length, r.skipped));
      onChanged();
    });

  const undo = () =>
    guard(async () => {
      const r = await booksApi.undoSplit(bookId);
      setScan(null);
      setNotice(
        r.skipped > 0
          ? t`Restored ${r.restored} chapters; ${r.skipped} had changed since and were left alone.`
          : t`Restored the chapters from before the last bulk split.`,
      );
      onChanged();
    });

  return { pattern, setPattern, patternValid: pattern === '' || re !== null, gaps, onlyGaps, setOnlyGaps, scan, preview, busy, notice, runScan, apply, applyOne, undo };
}
