// The choices of a Reflow preview (spec 021 C) and how a Chapter looks with them.
import type { Paragraph, ReflowChapter, ReflowChoice, Sentence } from '../api/books';

/** What the author changed in one Chapter. Kept until the Reflow runs; it counts for the text it was made on. */
export interface Choice {
  version: string;
  /** Unset while the author has not ticked or unticked the Chapter. */
  ticked?: boolean;
  /** Proposed breaks taken out. */
  removed: number[];
}

export type Choices = Record<string, Choice>;

/** Chapters with audio start unticked: a new pause makes their audio Outdated. */
export const isTicked = (choices: Choices, chapter: ReflowChapter, hasAudio: boolean): boolean => choices[chapter.chapter]?.ticked ?? !hasAudio;

export const breaksOf = (choices: Choices, chapter: ReflowChapter): number[] => {
  const removed = new Set(choices[chapter.chapter]?.removed);
  return removed.size === 0 ? chapter.breaks : chapter.breaks.filter((b) => !removed.has(b));
};

const changed = (choices: Choices, chapter: ReflowChapter, patch: Partial<Choice>): Choices => ({
  ...choices,
  [chapter.chapter]: { ...(choices[chapter.chapter] ?? { removed: [] }), ...patch, version: chapter.version },
});

export const tickChapter = (choices: Choices, chapter: ReflowChapter, ticked: boolean): Choices => changed(choices, chapter, { ticked });

/** Takes a proposed break out, or puts it back. */
export function toggleBreak(choices: Choices, chapter: ReflowChapter, at: number): Choices {
  const removed = choices[chapter.chapter]?.removed ?? [];
  return changed(choices, chapter, { removed: removed.includes(at) ? removed.filter((b) => b !== at) : [...removed, at] });
}

/**
 * Drops the choices made on a text that is not the one previewed any more. `inScope` says which Chapters the
 * preview covers: of the others nothing is known. `dropped` counts the Chapters whose choices went.
 */
export function reconcile(choices: Choices, found: ReflowChapter[], inScope: (chapterId: string) => boolean): { choices: Choices; dropped: number } {
  const versions = new Map(found.map((c) => [c.chapter, c.version]));
  const stale = Object.keys(choices).filter((id) => inScope(id) && versions.get(id) !== choices[id].version);
  if (stale.length === 0) return { choices, dropped: 0 };
  const kept = { ...choices };
  for (const id of stale) delete kept[id];
  return { choices: kept, dropped: stale.length };
}

/** What the command sends: the ticked Chapters that still have a break. */
export function applied(choices: Choices, found: ReflowChapter[], hasAudio: (chapterId: string) => boolean): ReflowChoice[] {
  const out: ReflowChoice[] = [];
  for (const c of found) {
    const breaks = breaksOf(choices, c);
    if (isTicked(choices, c, hasAudio(c.chapter)) && breaks.length > 0) out.push({ chapter: c.chapter, version: c.version, breaks });
  }
  return out;
}

/** A stretch of one paragraph of the preview. `back` is the taken-out break before it. */
export interface Run {
  from: number;
  sentences: Sentence[];
  back?: number;
}

/** One paragraph as the Chapter would look. */
export interface Row {
  key: string;
  kind: Paragraph['kind'];
  /** The new break before this paragraph, as a Sentence position. */
  at?: number;
  runs: Run[];
}

export function previewRows(paragraphs: Paragraph[], breaks: number[], removed: number[]): Row[] {
  const proposed = new Set(breaks);
  const out = new Set(removed);
  const rows: Row[] = [];
  let position = 0;
  paragraphs.forEach((p, index) => {
    let row: Row = { key: `p${index}`, kind: p.kind, runs: [] };
    let run: Run = { from: position, sentences: [] };
    p.sentences.forEach((sentence, i) => {
      const at = position + i;
      if (i > 0 && proposed.has(at)) {
        row.runs.push(run);
        if (out.has(at)) run = { from: at, sentences: [], back: at };
        else {
          rows.push(row);
          row = { key: `b${at}`, kind: p.kind, at, runs: [] };
          run = { from: at, sentences: [] };
        }
      }
      run.sentences.push(sentence);
    });
    row.runs.push(run);
    rows.push(row);
    position += p.sentences.length;
  });
  return rows;
}

const key = (bookId: string) => `audiobook.reflowChoices.${bookId}`;

/** Choices stay in this browser tab until the command runs. A blocked storage only loses the memory. */
export function loadReflowChoices(bookId: string): Choices {
  try {
    const saved = JSON.parse(sessionStorage.getItem(key(bookId)) ?? 'null') as Choices | null;
    return saved && typeof saved === 'object' ? saved : {};
  } catch {
    return {};
  }
}

export function saveReflowChoices(bookId: string, choices: Choices): void {
  try {
    sessionStorage.setItem(key(bookId), JSON.stringify(choices));
  } catch {
    // not remembered
  }
}
