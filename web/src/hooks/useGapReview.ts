import { useCallback, useMemo, useState } from 'react';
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
}

/** Finds jumps in chapter numbers, scans for the headings hidden inside chapters, and splits them. */
export function useGapReview({ bookId, chapters, onChanged, onError }: Options) {
  const { t } = useLingui();
  const [pattern, setPatternState] = useState(() => loadPattern(bookId));
  const [onlyGaps, setOnlyGaps] = useState(false);
  const [scan, setScan] = useState<Map<string, ScanMatch[]> | null>(null);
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

  const apply = (items: PreviewItem[]) =>
    guard(async () => {
      const r = await booksApi.splitBulk(bookId, items.map((i) => ({ chapter: i.id, paragraphs: i.cuts })));
      setScan(null);
      setNotice(r.skipped > 0 ? t`Created ${r.created} chapters, skipped ${r.skipped}.` : t`Created ${r.created} chapters.`);
      onChanged();
    });

  const undo = () =>
    guard(async () => {
      await booksApi.undoSplit(bookId);
      setScan(null);
      setNotice(t`Restored the chapters from before the last bulk split.`);
      onChanged();
    });

  return { pattern, setPattern, patternValid: pattern === '' || re !== null, gaps, onlyGaps, setOnlyGaps, scan, preview, busy, notice, runScan, apply, undo };
}
