export interface BookSummary {
  id: string;
  title: string;
  author: string;
  language: 'vi' | 'en';
  sourceFormat: string;
  sourceFileName: string;
  hasCover: boolean;
  voice: string;
  speed: number;
  chapterCount: number;
  createdAt: string;
  updatedAt: string;
}

export interface ChapterStat {
  id: string;
  title: string;
  excluded: boolean;
  paragraphCount: number;
  characterCount: number;
}

/** MARC relator codes the Studio offers for a Contributor. */
export const CONTRIBUTOR_ROLES = ['trl', 'edt', 'ill', 'com', 'pbl', 'ctb'] as const;
export type ContributorRole = (typeof CONTRIBUTOR_ROLES)[number];

export interface Contributor {
  name: string;
  role: ContributorRole;
}

export interface MetadataInput {
  title: string;
  author: string;
  language: string;
  /** Left out keeps the Book's value; an empty list or string clears it. */
  contributors?: Contributor[];
  credits?: string;
}

export interface BookDetail extends BookSummary {
  chapters: ChapterStat[];
  contributors: Contributor[];
  credits: string;
  /** True when the last bulk split can still be undone. */
  undoSplit: boolean;
}

export interface ChapterScan {
  id: string;
  matches: { paragraph: number; number: number; text: string }[];
}

export interface Sentence {
  id: string;
  text: string;
}

export interface Paragraph {
  kind: 'text' | 'heading';
  sentences: Sentence[];
}

export interface ChapterContent {
  id: string;
  title: string;
  excluded: boolean;
  paragraphs: Paragraph[];
}

/** Error carrying the server's `{error}` message so the UI can show it as is. */
export class ApiError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init);
  if (!res.ok) {
    let message = `Request failed with status ${res.status}`;
    try {
      const body = (await res.json()) as { error?: string };
      if (body.error) message = body.error;
    } catch {
      // keep the generic message
    }
    throw new ApiError(res.status, message);
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

function json(method: string, body: unknown): RequestInit {
  return { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) };
}

const base = '/api/studio/books';
const bookUrl = (id: string) => `${base}/${encodeURIComponent(id)}`;
const chapterUrl = (id: string, cid: string) => `${bookUrl(id)}/chapters/${encodeURIComponent(cid)}`;

export const booksApi = {
  list: () => request<BookSummary[]>(base),
  get: (id: string) => request<BookDetail>(bookUrl(id)),
  upload: (file: File) => {
    const form = new FormData();
    form.append('file', file);
    return request<BookSummary>(base, { method: 'POST', body: form });
  },
  updateMetadata: (id: string, meta: MetadataInput) =>
    request<BookSummary>(bookUrl(id), json('PUT', meta)),
  remove: (id: string) => request<void>(bookUrl(id), { method: 'DELETE' }),
  /** `version` (the book's updatedAt) changes the URL after a replacement so no cache serves the old image. */
  coverUrl: (id: string, version?: string) => `${bookUrl(id)}/cover${version ? `?v=${encodeURIComponent(version)}` : ''}`,
  setCover: (id: string, jpeg: Blob) =>
    request<void>(`${bookUrl(id)}/cover`, { method: 'PUT', headers: { 'Content-Type': 'image/jpeg' }, body: jpeg }),
  removeCover: (id: string) => request<void>(`${bookUrl(id)}/cover`, { method: 'DELETE' }),
  chapter: (id: string, cid: string) => request<ChapterContent>(chapterUrl(id, cid)),
  updateChapter: (id: string, cid: string, patch: { title?: string; excluded?: boolean }) =>
    request<unknown>(chapterUrl(id, cid), json('PATCH', patch)),
  /** Includes or excludes many Chapters in one write; an unknown id refuses the whole request. */
  setExcluded: (id: string, ids: string[], excluded: boolean) => request<void>(`${bookUrl(id)}/chapters`, json('PATCH', { ids, excluded })),
  mergeNext: (id: string, cid: string) => request<void>(`${chapterUrl(id, cid)}/merge-next`, { method: 'POST' }),
  split: (id: string, cid: string, paragraph: number, title?: string) =>
    request<{ id: string }>(`${chapterUrl(id, cid)}/split`, json('POST', { paragraph, title: title ?? '' })),
  /** Headings inside every chapter that match a pattern (Go regexp syntax, case-insensitive). */
  scan: (id: string, pattern: string) => request<{ chapters: ChapterScan[] }>(`${bookUrl(id)}/scan`, json('POST', { pattern })),
  splitBulk: (id: string, cuts: { chapter: string; paragraphs: number[] }[]) =>
    request<{ created: number; skipped: number }>(`${bookUrl(id)}/split-bulk`, json('POST', { cuts })),
  undoSplit: (id: string) => request<{ restored: number; skipped: number }>(`${bookUrl(id)}/split-bulk/undo`, { method: 'POST' }),
  splitMany: (id: string, cid: string, paragraphs: number[]) =>
    request<{ created: { id: string; title: string }[]; skipped: number }>(
      `${chapterUrl(id, cid)}/split-many`,
      json('POST', { paragraphs }),
    ),
  editParagraph: (id: string, cid: string, n: number, text: string) =>
    request<void>(`${chapterUrl(id, cid)}/paragraphs/${n}`, json('PUT', { text })),
  deleteParagraph: (id: string, cid: string, n: number) =>
    request<void>(`${chapterUrl(id, cid)}/paragraphs/${n}`, { method: 'DELETE' }),
};
