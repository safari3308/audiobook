import { useCallback, useMemo, useState } from 'react';
import type { ChapterStat } from '../api/books';
import type { ChapterNarration } from '../api/narration';
import type { Gaps } from '../lib/chapterGaps';
import { matchesFilter, visibleChapters, type StateFilter } from '../lib/chapterFilter';
import { selectRange, toggleOne } from '../lib/selection';

interface Options {
  chapters: ChapterStat[];
  narration?: Map<string, ChapterNarration>;
  gaps: Gaps;
  query: string;
  filter: StateFilter;
  /** The open Chapter: it stays in a state filter it matched while open, until another one is opened. */
  currentId?: string;
}

/** The rows the Chapter list shows, and which Chapters are selected. */
export function useChapterRows({ chapters, narration, gaps, query, filter, currentId }: Options) {
  const [kept, setKept] = useState<{ filter: StateFilter; id: string } | null>(null);
  const current = useMemo(() => chapters.find((c) => c.id === currentId), [chapters, currentId]);
  const matches = current !== undefined && matchesFilter(current, { filter, narration, gaps });
  const isKept = current !== undefined && kept?.filter === filter && kept.id === current.id;
  if (matches && !isKept) setKept({ filter, id: current.id });
  else if (kept && !matches && !isKept) setKept(null);
  const keep = isKept ? current.id : undefined;
  const rows = useMemo(() => visibleChapters(chapters, { query, filter, narration, gaps }, keep), [chapters, query, filter, narration, gaps, keep]);

  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  const [anchor, setAnchor] = useState<string | null>(null);
  /** Changes one Chapter, or with `range` every row shown between the last one changed and this one. */
  const select = useCallback(
    (id: string, range: boolean) => {
      setSelected((prev) => (range ? selectRange(prev, rows.map((c) => c.id), anchor, id, !prev.has(id)) : toggleOne(prev, id)));
      setAnchor(id);
    },
    [rows, anchor]
  );
  const clear = useCallback(() => {
    setSelected(new Set());
    setAnchor(null);
  }, []);
  /** Selected Chapters in Book order; ones that no longer exist are gone from it. */
  const chosen = useMemo(() => (selected.size === 0 ? [] : chapters.filter((c) => selected.has(c.id))), [chapters, selected]);

  return { rows, selected, chosen, select, clear };
}
