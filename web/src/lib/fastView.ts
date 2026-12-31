import type { Block } from './editorText';

/** Chapters at or above this paragraph count open in Fast View by default. */
export const FAST_VIEW_MIN_PARAGRAPHS = 400;
/** Chapters at or above this total character count open in Fast View by default. */
export const FAST_VIEW_MIN_CHARS = 80_000;

export interface ChapterMetrics {
  paragraphs: number;
  characters: number;
}

export interface TextSegment {
  from: number;
  to: number;
  matched: boolean;
}

/** Counts paragraphs and total UTF-16 text length across a Chapter's blocks. */
export function chapterMetrics(blocks: readonly Block[]): ChapterMetrics {
  let characters = 0;
  for (let i = 0; i < blocks.length; i++) characters += blocks[i].text.length;
  return { paragraphs: blocks.length, characters };
}

/** Whether a Chapter exceeds the Fast View threshold on paragraphs or characters. */
export function isLargeChapter(blocks: readonly Block[]): boolean {
  const { paragraphs, characters } = chapterMetrics(blocks);
  return paragraphs >= FAST_VIEW_MIN_PARAGRAPHS || characters >= FAST_VIEW_MIN_CHARS;
}

/**
 * Splits `text` into contiguous non-overlapping segments marked with whether they matched `re`.
 * Resets `re.lastIndex` and guards against zero-length matches and non-global regexes.
 */
export function highlightRanges(text: string, re: RegExp | null): TextSegment[] {
  if (!re) return [{ from: 0, to: text.length, matched: false }];
  const matcher = re.global ? re : new RegExp(re.source, `${re.flags}g`);
  matcher.lastIndex = 0;
  const segments: TextSegment[] = [];
  let pos = 0;
  let match: RegExpExecArray | null;
  while ((match = matcher.exec(text)) !== null) {
    if (match[0] === '') {
      matcher.lastIndex = match.index + 1;
      continue;
    }
    if (match.index > pos) segments.push({ from: pos, to: match.index, matched: false });
    const end = match.index + match[0].length;
    segments.push({ from: match.index, to: end, matched: true });
    pos = end;
  }
  matcher.lastIndex = 0;
  if (pos === 0) return [{ from: 0, to: text.length, matched: false }];
  if (pos < text.length) segments.push({ from: pos, to: text.length, matched: false });
  return segments;
}
