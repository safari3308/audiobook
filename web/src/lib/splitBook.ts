import type { ChapterStat, SplitBookPart } from '../api/books';
import { choiceOf } from './chapterChoice';
import { MAX_SERIES_LENGTH, normalizeSeriesName, parseSeriesIndex } from './series';

export interface SplitDraftPart {
  id: string;
  title: string;
  startChapterId: string;
  endChapterId: string;
  series: string;
  seriesIndex: string;
}

export interface SplitRangeStats {
  /** Non-introduction Chapters in the selected range. */
  chapterCount: number;
  /** Chapters that will actually be copied after applying skipLeaveOut. */
  includedCount: number;
  /** Sum of characterCount of the included Chapters. */
  characterCount: number;
  valid: boolean;
}

export type SplitPartError = 'title' | 'range' | 'empty' | 'seriesIndex' | 'seriesLength';

export interface SplitValidation {
  valid: boolean;
  partErrors: Record<string, SplitPartError>;
  requestParts: SplitBookPart[];
}

/** Filters out Introduction Chapters, which Split Book always omits from source ranges. */
export function splittableChapters(chapters: readonly ChapterStat[]): ChapterStat[] {
  return chapters.filter((c) => c.kind !== 'introduction');
}

/** Computes Chapter count and character count for an inclusive Chapter range. */
export function rangeStats(
  chapters: readonly ChapterStat[],
  startChapterId: string,
  endChapterId: string,
  skipLeaveOut: boolean,
): SplitRangeStats {
  const startOrd = chapters.findIndex((c) => c.id === startChapterId);
  const endOrd = chapters.findIndex((c) => c.id === endChapterId);
  if (startOrd < 0 || endOrd < 0 || startOrd > endOrd) {
    return { chapterCount: 0, includedCount: 0, characterCount: 0, valid: false };
  }
  let chapterCount = 0;
  let includedCount = 0;
  let characterCount = 0;
  for (let i = startOrd; i <= endOrd; i++) {
    const c = chapters[i];
    if (c.kind === 'introduction') continue;
    chapterCount++;
    if (skipLeaveOut && choiceOf(c) === 'leaveOut') continue;
    includedCount++;
    characterCount += c.characterCount;
  }
  return { chapterCount, includedCount, characterCount, valid: true };
}

/** Validates all draft parts and builds the request payload for POST /api/studio/books/{id}/split-book. */
export function validateSplitDraft(
  parts: readonly SplitDraftPart[],
  chapters: readonly ChapterStat[],
  skipLeaveOut: boolean,
): SplitValidation {
  const partErrors: Record<string, SplitPartError> = {};
  const requestParts: SplitBookPart[] = [];

  for (const part of parts) {
    const title = part.title.trim();
    const series = normalizeSeriesName(part.series);
    const parsedIndex = parseSeriesIndex(part.seriesIndex);
    const stats = rangeStats(chapters, part.startChapterId, part.endChapterId, skipLeaveOut);

    if (!title) {
      partErrors[part.id] = 'title';
      continue;
    }
    if (Array.from(series).length > MAX_SERIES_LENGTH) {
      partErrors[part.id] = 'seriesLength';
      continue;
    }
    if (!parsedIndex.valid) {
      partErrors[part.id] = 'seriesIndex';
      continue;
    }
    if (!stats.valid) {
      partErrors[part.id] = 'range';
      continue;
    }
    if (stats.includedCount === 0) {
      partErrors[part.id] = 'empty';
      continue;
    }

    const reqPart: SplitBookPart = {
      title,
      startChapterId: part.startChapterId,
      endChapterId: part.endChapterId,
    };
    if (series) {
      reqPart.series = series;
      reqPart.seriesIndex = parsedIndex.value;
    }
    requestParts.push(reqPart);
  }

  return {
    valid: parts.length > 0 && Object.keys(partErrors).length === 0,
    partErrors,
    requestParts,
  };
}

let draftCounter = 0;
export function nextDraftId(): string {
  draftCounter += 1;
  return `part-${draftCounter}`;
}

/** Creates a default draft part covering the given (or full splittable) range. */
export function createDraftPart(
  chapters: readonly ChapterStat[],
  opts: { title: string; startChapterId?: string; endChapterId?: string; series?: string; seriesIndex?: string },
): SplitDraftPart {
  const usable = splittableChapters(chapters);
  const startChapterId = opts.startChapterId ?? usable[0]?.id ?? '';
  const endChapterId = opts.endChapterId ?? usable.at(-1)?.id ?? '';
  return {
    id: nextDraftId(),
    title: opts.title,
    startChapterId,
    endChapterId,
    series: opts.series ?? '',
    seriesIndex: opts.seriesIndex ?? '',
  };
}

/** Creates a new draft part positioned immediately after the last part when possible. */
export function appendDraftPart(
  existing: readonly SplitDraftPart[],
  chapters: readonly ChapterStat[],
  bookTitle: string,
  series: string,
): SplitDraftPart {
  const usable = splittableChapters(chapters);
  const last = existing.at(-1);
  const lastEnd = last ? usable.findIndex((c) => c.id === last.endChapterId) : -1;
  const startIdx = lastEnd >= 0 && lastEnd + 1 < usable.length ? lastEnd + 1 : 0;
  const startChapterId = usable[startIdx]?.id ?? '';
  const endChapterId = usable.at(-1)?.id ?? startChapterId;
  const num = existing.length + 1;
  const baseSeries = normalizeSeriesName(series) || bookTitle.trim();
  return createDraftPart(chapters, {
    title: bookTitle.trim() ? `${bookTitle.trim()} - ${num}` : String(num),
    startChapterId,
    endChapterId,
    series: baseSeries,
    seriesIndex: String(num),
  });
}

/** Moves an element in an array from one index to another without mutating the source array. */
export function moveItem<T>(items: readonly T[], from: number, to: number): T[] {
  if (from === to || from < 0 || to < 0 || from >= items.length || to >= items.length) {
    return [...items];
  }
  const next = [...items];
  const [moved] = next.splice(from, 1);
  next.splice(to, 0, moved);
  return next;
}

const VOLUME_PREFIX_PATTERNS: { kind: string; format: (num: string) => string; re: RegExp }[] = [
  { kind: 'quyen', format: (n) => `Quyển ${n}`, re: /^(?:quyển|quyen)\s+(\d+(?:\.\d+)?)(?=$|[\s:.,\-–—])/iu },
  { kind: 'tap', format: (n) => `Tập ${n}`, re: /^(?:tập|tap)\s+(\d+(?:\.\d+)?)(?=$|[\s:.,\-–—])/iu },
  { kind: 'q', format: (n) => `Q.${n}`, re: /^q\.?\s*(\d+(?:\.\d+)?)(?=$|[\s:.,\-–—])/iu },
  { kind: 'book', format: (n) => `Book ${n}`, re: /^book\s+(\d+(?:\.\d+)?)(?=$|[\s:.,\-–—])/iu },
  { kind: 'part', format: (n) => `Part ${n}`, re: /^part\s+(\d+(?:\.\d+)?)(?=$|[\s:.,\-–—])/iu },
  { kind: 'vol', format: (n) => `Vol.${n}`, re: /^vol(?:ume)?\.?\s*(\d+(?:\.\d+)?)(?=$|[\s:.,\-–—])/iu },
];

interface PrefixMatch {
  key: string;
  label: string;
  number: string;
}

function matchVolumePrefix(title: string): PrefixMatch | null {
  const trimmed = title.trim();
  for (const p of VOLUME_PREFIX_PATTERNS) {
    const m = p.re.exec(trimmed);
    if (m) {
      const rawNum = m[1];
      const numVal = Number(rawNum);
      if (!Number.isFinite(numVal)) return null;
      const normalized = String(numVal);
      return { key: `${p.kind}:${normalized}`, label: p.format(normalized), number: normalized };
    }
  }
  return null;
}

/**
 * Detects contiguous runs of repeated volume prefixes in Chapter titles (such as Q.1, Quyển 1,
 * Tập 1, Book 1, Part 1, Vol.1) and returns editable draft ranges. Returns [] when fewer than 2
 * groups are detected.
 */
export function suggestSplitParts(
  chapters: readonly ChapterStat[],
  bookTitle: string,
  existingSeries?: string,
): SplitDraftPart[] {
  const usable = splittableChapters(chapters);
  const groups: { key: string; label: string; number: string; startId: string; endId: string }[] = [];

  for (const c of usable) {
    const hit = matchVolumePrefix(c.title);
    if (!hit) {
      if (groups.length > 0) {
        groups[groups.length - 1].endId = c.id;
      }
      continue;
    }
    const last = groups.at(-1);
    if (last && last.key === hit.key) {
      last.endId = c.id;
    } else {
      groups.push({ key: hit.key, label: hit.label, number: hit.number, startId: c.id, endId: c.id });
    }
  }

  if (groups.length < 2) return [];
  const baseTitle = bookTitle.trim();
  const series = normalizeSeriesName(existingSeries) || baseTitle;
  return groups.map((g) => ({
    id: nextDraftId(),
    title: baseTitle ? `${baseTitle} - ${g.label}` : g.label,
    startChapterId: g.startId,
    endChapterId: g.endId,
    series,
    seriesIndex: g.number,
  }));
}
