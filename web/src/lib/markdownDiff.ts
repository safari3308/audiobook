import type { MarkdownDiffRow } from '../api/books';

export interface TextCounts {
  chars: number;
  words: number;
}

export interface CharDelta {
  delta: number;
  percent: number;
}

export type InlineDiffKind = 'equal' | 'added' | 'removed';

export interface InlineDiffPart {
  kind: InlineDiffKind;
  text: string;
}

export interface InlineDiffResult {
  before: InlineDiffPart[];
  after: InlineDiffPart[];
}

const MAX_DIFF_CELLS = 40_000;
const TOKEN_RE = /[\p{L}\p{M}\p{N}]+|\s+|[^\p{L}\p{M}\p{N}\s]/gu;

/** Counts Unicode code points (matching Go `utf8.RuneCountInString`) and whitespace-delimited words. */
export function countMarkdown(text: string): TextCounts {
  let chars = 0;
  for (let i = 0; i < text.length; i++) {
    const code = text.charCodeAt(i);
    if (code >= 0xd800 && code <= 0xdbff && i + 1 < text.length) {
      const next = text.charCodeAt(i + 1);
      if (next >= 0xdc00 && next <= 0xdfff) i++;
    }
    chars++;
  }
  const trimmed = text.trim();
  const words = trimmed === '' ? 0 : trimmed.split(/\s+/).length;
  return { chars, words };
}

/** Returns signed character difference and rounded percentage change relative to `beforeChars`. */
export function charDelta(beforeChars: number, afterChars: number): CharDelta {
  const delta = afterChars - beforeChars;
  const percent = beforeChars > 0 ? Math.round((delta / beforeChars) * 100) : 0;
  return { delta, percent };
}

/** Filters paragraph diff rows to changed-only unless `showUnchanged` is enabled. */
export function filterDiffRows(rows: readonly MarkdownDiffRow[], showUnchanged: boolean): MarkdownDiffRow[] {
  return showUnchanged ? [...rows] : rows.filter((r) => r.kind !== 'unchanged');
}

function tokenize(text: string): string[] {
  if (text === '') return [];
  return text.match(TOKEN_RE) ?? [];
}

function pushPart(parts: InlineDiffPart[], kind: InlineDiffKind, text: string) {
  if (text === '') return;
  const last = parts.at(-1);
  if (last && last.kind === kind) {
    last.text += text;
  } else {
    parts.push({ kind, text });
  }
}

function diffSequence(a: readonly string[], b: readonly string[]): InlineDiffResult {
  const n = a.length;
  const m = b.length;
  const before: InlineDiffPart[] = [];
  const after: InlineDiffPart[] = [];

  let head = 0;
  while (head < n && head < m && a[head] === b[head]) {
    pushPart(before, 'equal', a[head]);
    pushPart(after, 'equal', b[head]);
    head++;
  }

  let aEnd = n;
  let bEnd = m;
  while (aEnd > head && bEnd > head && a[aEnd - 1] === b[bEnd - 1]) {
    aEnd--;
    bEnd--;
  }

  const aMid = a.slice(head, aEnd);
  const bMid = b.slice(head, bEnd);

  if (aMid.length > 0 || bMid.length > 0) {
    if (aMid.length === 0) {
      pushPart(after, 'added', bMid.join(''));
    } else if (bMid.length === 0) {
      pushPart(before, 'removed', aMid.join(''));
    } else if (aMid.length * bMid.length > MAX_DIFF_CELLS) {
      pushPart(before, 'removed', aMid.join(''));
      pushPart(after, 'added', bMid.join(''));
    } else {
      const stride = bMid.length + 1;
      const dp = new Int32Array((aMid.length + 1) * stride);
      for (let i = aMid.length - 1; i >= 0; i--) {
        for (let j = bMid.length - 1; j >= 0; j--) {
          if (aMid[i] === bMid[j]) {
            dp[i * stride + j] = dp[(i + 1) * stride + (j + 1)] + 1;
          } else {
            const down = dp[(i + 1) * stride + j];
            const right = dp[i * stride + (j + 1)];
            dp[i * stride + j] = down >= right ? down : right;
          }
        }
      }
      let i = 0;
      let j = 0;
      while (i < aMid.length && j < bMid.length) {
        if (aMid[i] === bMid[j]) {
          pushPart(before, 'equal', aMid[i]);
          pushPart(after, 'equal', bMid[j]);
          i++;
          j++;
        } else if (dp[(i + 1) * stride + j] >= dp[i * stride + (j + 1)]) {
          pushPart(before, 'removed', aMid[i]);
          i++;
        } else {
          pushPart(after, 'added', bMid[j]);
          j++;
        }
      }
      while (i < aMid.length) {
        pushPart(before, 'removed', aMid[i++]);
      }
      while (j < bMid.length) {
        pushPart(after, 'added', bMid[j++]);
      }
    }
  }

  for (let k = 0; k < n - aEnd; k++) {
    pushPart(before, 'equal', a[aEnd + k]);
    pushPart(after, 'equal', b[bEnd + k]);
  }

  return { before, after };
}

/**
 * Computes an inline word diff between `before` and `after`, automatically refining a single
 * changed word/token down to Unicode code points so typo and diacritic edits stand out clearly.
 */
export function inlineDiff(before: string, after: string): InlineDiffResult {
  if (before === after) {
    if (before === '') return { before: [], after: [] };
    return {
      before: [{ kind: 'equal', text: before }],
      after: [{ kind: 'equal', text: after }],
    };
  }

  const aTokens = tokenize(before);
  const bTokens = tokenize(after);

  let head = 0;
  while (head < aTokens.length && head < bTokens.length && aTokens[head] === bTokens[head]) {
    head++;
  }
  let aEnd = aTokens.length;
  let bEnd = bTokens.length;
  while (aEnd > head && bEnd > head && aTokens[aEnd - 1] === bTokens[bEnd - 1]) {
    aEnd--;
    bEnd--;
  }

  // Refine single-token replacements (e.g. a typo or Vietnamese diacritic fix) at character level.
  if (aEnd - head === 1 && bEnd - head === 1) {
    const aWord = aTokens[head];
    const bWord = bTokens[head];
    const aChars = Array.from(aWord);
    const bChars = Array.from(bWord);
    if (aChars.length * bChars.length <= MAX_DIFF_CELLS && aWord.trim() !== '' && bWord.trim() !== '') {
      const prefix = aTokens.slice(0, head).join('');
      const suffix = aTokens.slice(aEnd).join('');
      const mid = diffSequence(aChars, bChars);
      const outBefore: InlineDiffPart[] = [];
      const outAfter: InlineDiffPart[] = [];
      pushPart(outBefore, 'equal', prefix);
      pushPart(outAfter, 'equal', prefix);
      for (const p of mid.before) pushPart(outBefore, p.kind, p.text);
      for (const p of mid.after) pushPart(outAfter, p.kind, p.text);
      pushPart(outBefore, 'equal', suffix);
      pushPart(outAfter, 'equal', suffix);
      return { before: outBefore, after: outAfter };
    }
  }

  return diffSequence(aTokens, bTokens);
}
