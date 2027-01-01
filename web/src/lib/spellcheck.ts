import type { SpellIssue, SpellReplacement } from '../api/spellcheck';

export type SpellFilter = 'all' | 'spelling' | 'context';

export interface SpellIssueGroup {
  chapterId: string;
  title: string;
  issues: SpellIssue[];
}

export interface SpellJumpTarget {
  chapterId: string;
  paragraphIndex: number;
  start: number;
  end: number;
  original: string;
  issueId: string;
  nonce: number;
}

export interface HighlightSegment {
  from: number;
  to: number;
  matched: boolean;
  spell: boolean;
}

/** Normalizes a dictionary word to match backend NFC + lowercase + collapsed-space normalization. */
export function normalizeDictWord(word: string): string {
  return word.trim().replace(/\s+/g, ' ').normalize('NFC').toLowerCase();
}

/** Filters Spell Check issues by active filter and session-ignored issue IDs. */
export function filterSpellIssues(
  issues: readonly SpellIssue[],
  filter: SpellFilter,
  ignored: ReadonlySet<string>
): SpellIssue[] {
  return issues.filter((issue) => {
    if (ignored.has(issue.id)) return false;
    if (filter === 'spelling') return issue.source === 'offline';
    if (filter === 'context') return issue.source === 'llm';
    return true;
  });
}

/** Groups issues by Chapter, following the Book's Chapter order and omitting empty groups. */
export function groupIssuesByChapter(
  issues: readonly SpellIssue[],
  chapters: ReadonlyArray<{ id: string; title: string }>
): SpellIssueGroup[] {
  if (issues.length === 0) return [];
  const byChapter = new Map<string, SpellIssue[]>();
  for (const issue of issues) {
    const list = byChapter.get(issue.chapterId);
    if (list) list.push(issue);
    else byChapter.set(issue.chapterId, [issue]);
  }
  const groups: SpellIssueGroup[] = [];
  const seen = new Set<string>();
  for (const ch of chapters) {
    const list = byChapter.get(ch.id);
    if (list && list.length > 0) {
      groups.push({ chapterId: ch.id, title: ch.title, issues: list });
      seen.add(ch.id);
    }
  }
  for (const [chapterId, list] of byChapter) {
    if (!seen.has(chapterId)) {
      groups.push({ chapterId, title: chapterId, issues: list });
    }
  }
  return groups;
}

/** Removes issues whose normalized text matches the added dictionary word. */
export function withoutDictWord(issues: readonly SpellIssue[], word: string): SpellIssue[] {
  const target = normalizeDictWord(word);
  if (!target) return [...issues];
  return issues.filter((issue) => normalizeDictWord(issue.original) !== target);
}

/**
 * Converts issues into non-overlapping backend replacements using each issue's first suggestion.
 * Issues with no suggestion or identical replacement are skipped.
 */
export function buildSpellReplacements(issues: readonly SpellIssue[]): SpellReplacement[] {
  const byPara = new Map<number, SpellIssue[]>();
  for (const issue of issues) {
    const first = issue.suggestions[0];
    if (!first || first === issue.original) continue;
    if (issue.start < 0 || issue.end <= issue.start) continue;
    const list = byPara.get(issue.paragraphIndex);
    if (list) list.push(issue);
    else byPara.set(issue.paragraphIndex, [issue]);
  }

  const out: SpellReplacement[] = [];
  const paraIndices = Array.from(byPara.keys()).sort((a, b) => a - b);
  for (const paraIndex of paraIndices) {
    const sorted = byPara.get(paraIndex)!.sort((a, b) => a.start - b.start || a.end - b.end);
    let lastEnd = -1;
    for (const issue of sorted) {
      if (issue.start < lastEnd) continue;
      out.push({
        paragraphIndex: issue.paragraphIndex,
        start: issue.start,
        end: issue.end,
        original: issue.original,
        replacement: issue.suggestions[0],
      });
      lastEnd = issue.end;
    }
  }
  return out;
}

/**
 * Minimal structural interface of a ProseMirror doc used for UTF-16 offset mapping.
 * Keeping this independent of the TipTap runtime makes unit tests fast and direct.
 */
export interface BlockDoc {
  childCount: number;
  child: (index: number) => { isTextblock: boolean; nodeSize: number; content: { size: number } };
}

/**
 * Maps a paragraph index and UTF-16 offsets (with optional `lead` offset for read-aloud titles)
 * to ProseMirror document positions inside that block. Returns null when out of bounds.
 */
export function paragraphOffsetToPmPos(
  doc: BlockDoc,
  paragraphIndex: number,
  start: number,
  end: number,
  lead = 0
): { from: number; to: number } | null {
  const blockIndex = paragraphIndex - lead;
  if (blockIndex < 0 || blockIndex >= doc.childCount) return null;
  const block = doc.child(blockIndex);
  if (!block.isTextblock) return null;
  if (start < 0 || end <= start || end > block.content.size) return null;
  let offset = 0;
  for (let i = 0; i < blockIndex; i++) offset += doc.child(i).nodeSize;
  const base = offset + 1;
  return { from: base + start, to: base + end };
}

/**
 * Replaces the issues belonging to `chapterId` inside a book-wide issue list while preserving
 * chapter ordering as much as possible.
 */
export function replaceChapterIssues(
  existing: readonly SpellIssue[],
  chapterId: string,
  next: readonly SpellIssue[]
): SpellIssue[] {
  const others = existing.filter((i) => i.chapterId !== chapterId);
  return [...others, ...next];
}

/**
 * Splits a block's text into non-overlapping segments marking both find regex matches
 * and an optional jumped spell-issue span (used by Fast View without mounting TipTap).
 */
export function highlightSpellSegments(
  text: string,
  findRanges: ReadonlyArray<{ from: number; to: number; matched: boolean }>,
  spellSpan: { start: number; end: number } | null
): HighlightSegment[] {
  if (!spellSpan || spellSpan.start < 0 || spellSpan.end <= spellSpan.start || spellSpan.start >= text.length) {
    return findRanges.map((r) => ({ ...r, spell: false }));
  }
  const sFrom = Math.max(0, spellSpan.start);
  const sTo = Math.min(text.length, spellSpan.end);
  const out: HighlightSegment[] = [];
  for (const r of findRanges) {
    if (r.to <= sFrom || r.from >= sTo) {
      out.push({ ...r, spell: false });
      continue;
    }
    if (r.from < sFrom) out.push({ from: r.from, to: sFrom, matched: r.matched, spell: false });
    out.push({ from: Math.max(r.from, sFrom), to: Math.min(r.to, sTo), matched: r.matched, spell: true });
    if (r.to > sTo) out.push({ from: sTo, to: r.to, matched: r.matched, spell: false });
  }
  return out;
}
