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
  // Only rows that are shown can be selected: nothing may act on a Chapter the author cannot see. Another filter or
  // search starts over; a selected row that leaves the list by itself (a new state, a merge) leaves the selection.
  const view = `${filter}:${query}`;
  const [selectedIn, setSelectedIn] = useState(view);
  const chosen = useMemo(() => (selected.size === 0 ? [] : rows.filter((c) => selected.has(c.id))), [rows, selected]);
  if (selectedIn !== view) {
    setSelectedIn(view);
    setSelected(new Set());
    setAnchor(null);
  } else if (chosen.length < selected.size) setSelected(new Set(chosen.map((c) => c.id)));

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

  // What "select all" takes: not the open Chapter once it is listed only because it is open. Narrating a selection
  // with a finished Chapter in it makes every one of them anew, so it is only ever ticked by hand.
  const stays = keep !== undefined && !matches ? keep : undefined;
  const takeable = useMemo(() => rows.filter((c) => c.id !== stays).map((c) => c.id), [rows, stays]);
  const allTaken = takeable.every((id) => selected.has(id));
  /** The checkbox at the head of the list. */
  const head: { state: 'none' | 'some' | 'all'; disabled: boolean } = {
    state: chosen.length === 0 ? 'none' : allTaken ? 'all' : 'some',
    disabled: takeable.length === 0 && chosen.length === 0,
  };
  /** Selects every row it takes, also those the windowed list has not rendered; clears when all of them already are. */
  const toggleAll = useCallback(() => {
    setSelected((prev) => new Set(prev.size > 0 && takeable.every((id) => prev.has(id)) ? [] : [...prev, ...takeable]));
    setAnchor(null);
  }, [takeable]);

  /** `chosen` holds the selected Chapters in Book order. */
  return { rows, selected, chosen, head, select, toggleAll, clear };
}
