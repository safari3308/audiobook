import { ApiError, type OpenChapter } from './books';

/** Issue sources shared between offline Spell Check (Spec 046) and Context Proofread (Spec 047). */
export type SpellSource = 'offline' | 'llm';

/** Issue kinds shared between offline Spell Check (Spec 046) and Context Proofread (Spec 047). */
export type SpellKind = 'spelling' | 'syllable' | 'confusion' | 'ocr' | 'punctuation';

/**
 * Shared contract between offline Spell Check (Spec 046) and Context Proofread (Spec 047).
 * `start` and `end` are UTF-16 code unit offsets within the paragraph text so Go and
 * TipTap/ProseMirror agree even when surrogate-pair characters precede a flagged span.
 */
export interface SpellIssue {
  id: string;
  chapterId: string;
  paragraphIndex: number;
  start: number;
  end: number;
  original: string;
  suggestions: string[];
  reason?: string;
  source: SpellSource;
  kind: SpellKind;
}

export interface CheckResult {
  chapterId: string;
  issues: SpellIssue[];
  total: number;
  truncated?: boolean;
}

export interface ChapterIssueCount {
  chapterId: string;
  title: string;
  count: number;
}

export interface BookSpellSummary {
  bookId: string;
  language: string;
  allowEnglish: boolean;
  total: number;
  truncated?: boolean;
  chapters: ChapterIssueCount[];
  issues: SpellIssue[];
}

export interface BookDictionary {
  allowEnglish: boolean;
  words: string[];
}

export interface SpellReplacement {
  paragraphIndex: number;
  start: number;
  end: number;
  original: string;
  replacement: string;
}

export interface ApplySpellAllResult {
  chapter: OpenChapter;
  applied: number;
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init);
  if (!res.ok) {
    let message = `Request failed with status ${res.status}`;
    let current: OpenChapter | undefined;
    let ours = false;
    try {
      const body = (await res.json()) as { error?: string; current?: OpenChapter };
      if (body.error) message = body.error;
      ours = Boolean(body.error);
      current = body.current;
    } catch {
      // keep generic message
    }
    throw new ApiError(res.status, message, current, !ours);
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

function json(method: string, body: unknown): RequestInit {
  return { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) };
}

const booksBase = '/api/studio/books';
const bookUrl = (id: string) => `${booksBase}/${encodeURIComponent(id)}`;
const chapterUrl = (id: string, cid: string) => `${bookUrl(id)}/chapters/${encodeURIComponent(cid)}`;

export const spellcheckApi = {
  checkBook: (bookId: string, opts?: { includeExcluded?: boolean; maxIssues?: number }, signal?: AbortSignal) =>
    request<BookSpellSummary>(`${bookUrl(bookId)}/spellcheck`, {
      ...json('POST', opts ?? {}),
      signal,
    }),

  checkChapter: (bookId: string, chapterId: string, paragraphs?: string[], signal?: AbortSignal) =>
    request<CheckResult>(`${chapterUrl(bookId, chapterId)}/spellcheck`, {
      ...json('POST', paragraphs !== undefined ? { paragraphs } : {}),
      signal,
    }),

  applyAll: (bookId: string, chapterId: string, base: string, replacements: SpellReplacement[]) =>
    request<ApplySpellAllResult>(`${chapterUrl(bookId, chapterId)}/spellcheck/apply-all`, json('POST', { base, replacements })),

  getBookDictionary: (bookId: string, signal?: AbortSignal) =>
    request<BookDictionary>(`${bookUrl(bookId)}/dictionary`, { signal }),

  updateBookDictionary: (bookId: string, patch: { word?: string; allowEnglish?: boolean }) =>
    request<BookDictionary>(`${bookUrl(bookId)}/dictionary`, json('POST', patch)),

  removeBookDictionaryWord: (bookId: string, word: string) =>
    request<BookDictionary>(`${bookUrl(bookId)}/dictionary?word=${encodeURIComponent(word)}`, { method: 'DELETE' }),

  getStudioDictionary: async (signal?: AbortSignal): Promise<string[]> => {
    const res = await request<{ words: string[] }>('/api/studio/dictionary', { signal });
    return res.words ?? [];
  },

  addStudioDictionaryWord: async (word: string): Promise<string[]> => {
    const res = await request<{ words: string[] }>('/api/studio/dictionary', json('POST', { word }));
    return res.words ?? [];
  },

  removeStudioDictionaryWord: async (word: string): Promise<string[]> => {
    const res = await request<{ words: string[] }>(`/api/studio/dictionary?word=${encodeURIComponent(word)}`, { method: 'DELETE' });
    return res.words ?? [];
  },
};
