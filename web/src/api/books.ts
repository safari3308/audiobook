import type { ChapterChoice } from '../lib/chapterChoice';
import type { Mark } from '../lib/marks';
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
  series?: string;
  seriesIndex?: number;
  chapterCount: number;
  createdAt: string;
  updatedAt: string;
}

/** What a Reflow would do to one Chapter. */
export interface ReflowChapter {
  chapter: string;
  /** Identifies the text the breaks were found in. */
  version: string;
  /** Long paragraphs that get breaks, and paragraphs the Chapter has now. */
  long: number;
  paragraphs: number;
  /** Positions in the Chapter, counted in Sentences, of those that start a new paragraph. */
  breaks: number[];
}

export interface ReflowChoice {
  chapter: string;
  version: string;
  breaks: number[];
}

export interface ChapterStat {
  id: string;
  /** Paragraphs a Reflow would break up. */
  longParagraphCount?: number;
  title: string;
  /** Not narrated. Whether it is published depends on `textOnly`: see `choiceOf`. */
  excluded: boolean;
  textOnly?: boolean;
  /** Not narrated as the opening pages a review found, not by hand: Chapters split out of it are narrated. */
  openingPages?: boolean;
  /** Set on the Introduction, the Chapter Studio writes from the Book details. */
  kind?: 'introduction';
  /** The author changed the Introduction by hand: it no longer follows the Book details. */
  edited?: boolean;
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
  series?: string;
  seriesIndex?: number;
}

export interface SplitBookPart {
  title: string;
  startChapterId: string;
  endChapterId: string;
  series?: string;
  seriesIndex?: number;
}

export interface SplitBookRequest {
  parts: SplitBookPart[];
  skipLeaveOut: boolean;
  addIntroduction: boolean;
}

export interface BookDetail extends BookSummary {
  chapters: ChapterStat[];
  contributors: Contributor[];
  credits: string;
  /** True when the last bulk split can still be undone. */
  undoSplit: boolean;
  /** True when the last Reflow can still be undone. */
  undoReflow?: boolean;
}

/** Why a match is not ticked: inside a Sentence, its number has a Chapter, a list of titles, no fitting number, or running text. */
export type ScanReason = 'inside' | 'exists' | 'contents' | 'order' | 'text';

/** A place where a new Chapter could start. Positions count characters (code points) in the paragraph's text. */
export interface ScanMatch {
  paragraph: number;
  offset: number;
  /** Where the proposed heading ends. */
  headingEnd: number;
  /** 0 when the match has no number. */
  number: number;
  text: string;
  title: string;
  before: string;
  after: string;
  /** Identifies the whole text of the paragraph. */
  hash: string;
  ticked: boolean;
  reason?: ScanReason;
}

export interface ChapterScan {
  id: string;
  matches: ScanMatch[];
}

/** A page before the first numbered Chapter that is proposed for Leave out, or for Text only when it has prose. */
export interface FrontPage {
  id: string;
  kind: 'contents' | 'information';
  snippet: string;
  /** Holds real text besides its list and labels: listed, not ticked. */
  prose?: boolean;
  /** Advertising lines: shown, never applied. */
  ads?: string[];
}

export type FrontField = 'title' | 'author' | 'translator' | 'editor' | 'source';

/** A labelled line found on a front page. */
export interface FrontDetail {
  chapter: string;
  field: FrontField;
  value: string;
  /** Holds a web address, a phone number or an offer to sell. */
  flagged?: boolean;
  /** Still holds another label, so it is probably more than one detail. */
  mixed?: boolean;
}

export interface FrontPages {
  pages: FrontPage[];
  details: FrontDetail[];
}

export interface ScanResult {
  chapters: ChapterScan[];
  /** The Book's first Chapter and the title of the heading it opens with, empty when it opens with other text. */
  first: { id: string; heading: string };
  front?: FrontPages;
}

export interface ScanCut {
  paragraph: number;
  offset: number;
  headingEnd: number;
  /** The text found there; the server refuses the split when it changed. */
  text: string;
  /** The paragraph it was found in; the server also refuses when the rest of it changed. */
  hash: string;
}

export interface BulkSplit {
  cuts: { chapter: string; cuts: ScanCut[] }[];
  /** What changes on the Book's first Chapter, which keeps the opening pages. */
  first?: { title: string; choice: ChapterChoice; openingPages: boolean };
}

export interface Sentence {
  id: string;
  text: string;
  /** Formatting, in code points of `text`. */
  marks?: Mark[];
}

export interface Paragraph {
  /** A scene break ("break") has no Sentences. */
  kind: 'text' | 'heading' | 'quote' | 'break';
  sentences: Sentence[];
}

export interface ChapterContent {
  id: string;
  title: string;
  excluded: boolean;
  textOnly?: boolean;
  kind?: 'introduction';
  edited?: boolean;
  paragraphs: Paragraph[];
}

/** A Chapter as the editor opens it. */
export interface OpenChapter extends ChapterContent {
  /** Identifies the title and text; a save names the one it is based on. */
  version: string;
  /** The first paragraph is a heading that gives the title: the two are one line. */
  headingTitle: boolean;
  /** The split that made this Chapter can still be taken back. */
  undoSplit?: boolean;
  /** The Chapter the text of this one was split off, while that can be undone. */
  splitFrom?: string;
}

/** The whole title and text of a Chapter. */
export interface TextSave {
  base: string;
  title: string;
  readAloud: boolean;
  paragraphs: { kind: Paragraph['kind']; text: string; marks?: Mark[] }[];
  formatted: boolean;
  /** Keeps the replaced text as a Version: the author chose theirs over another one. */
  keep: boolean;
}

/** Where a new Chapter starts: before `before` ends, in the paragraph with this text. */
export interface SplitPlace {
  base: string;
  paragraph: number;
  text: string;
  before: string;
}

export interface VersionInfo {
  n: number;
  time: string;
  title: string;
}

export interface Version extends VersionInfo {
  paragraphs: Paragraph[];
}

export type MarkdownDiffKind = 'unchanged' | 'modified' | 'added' | 'removed';

export interface MarkdownDiffRow {
  kind: MarkdownDiffKind;
  before?: string;
  after?: string;
  beforeIndex?: number;
  afterIndex?: number;
  beforeKind?: Paragraph['kind'];
  afterKind?: Paragraph['kind'];
}

export interface MarkdownSummary {
  unchanged: number;
  modified: number;
  added: number;
  removed: number;
  beforeParagraphs: number;
  afterParagraphs: number;
  beforeChars: number;
  afterChars: number;
  changed: boolean;
}

export interface MarkdownWarnings {
  paragraphCountChanged: boolean;
  largeShrink: boolean;
  audioOutdated: boolean;
}

export interface MarkdownPreview {
  version: string;
  summary: MarkdownSummary;
  warnings: MarkdownWarnings;
  diff: MarkdownDiffRow[];
}

export interface MarkdownExport {
  version: string;
  markdown: string;
}

/** Error carrying the server's `{error}` message so the UI can show it as is. */
export class ApiError extends Error {
  readonly status: number;
  /** The present Chapter, when a save or a restore was refused because it changed. */
  readonly current?: OpenChapter;
  /** The answer is not Studio's own: it has no `{error}`, as from a proxy in front of Studio. */
  readonly foreign: boolean;
  /** Names a refusal the UI explains in its own words. */
  code?: string;
  constructor(status: number, message: string, current?: OpenChapter, foreign = false) {
    super(message);
    this.status = status;
    this.current = current;
    this.foreign = foreign;
  }
  /** A proxy in front of Studio refused the request as too large; Studio never saw it. */
  get blockedByProxy() {
    return this.status === 413 && this.foreign;
  }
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
      // keep the generic message
    }
    // Studio says why in JSON; a proxy answers with a page of its own.
    throw new ApiError(res.status, message, current, !ours);
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

function json(method: string, body: unknown): RequestInit {
  return { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) };
}

const base = '/api/studio/books';
const SAVE_TIMEOUT = 60_000;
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
  chapter: (id: string, cid: string) => request<OpenChapter>(chapterUrl(id, cid)),
  /** Saves the whole title and text; a hanging request is given up, the save is tried again. */
  saveText: (id: string, cid: string, save: TextSave) =>
    request<OpenChapter>(`${chapterUrl(id, cid)}/text`, { ...json('PUT', save), signal: AbortSignal.timeout(SAVE_TIMEOUT) }),
  splitAt: (id: string, cid: string, place: SplitPlace) => request<{ id: string }>(`${chapterUrl(id, cid)}/split-at`, json('POST', place)),
  undoSplitAt: (id: string, cid: string) => request<void>(`${chapterUrl(id, cid)}/split-at/undo`, { method: 'POST' }),
  versions: (id: string, cid: string) => request<VersionInfo[]>(`${chapterUrl(id, cid)}/versions`),
  version: (id: string, cid: string, n: number) => request<Version>(`${chapterUrl(id, cid)}/versions/${n}`),
  /** Keeps a text the author gave up for the one saved meanwhile. */
  keepVersion: (id: string, cid: string, save: TextSave) => request<void>(`${chapterUrl(id, cid)}/versions`, json('POST', save)),
  restoreVersion: (id: string, cid: string, n: number, base: string) => request<OpenChapter>(`${chapterUrl(id, cid)}/versions/${n}/restore`, json('POST', { base })),
  updateChapter: (id: string, cid: string, patch: { title?: string; choice?: ChapterChoice }) =>
    request<unknown>(chapterUrl(id, cid), json('PATCH', patch)),
  /** Sets the choice of many Chapters in one write; an unknown id refuses the whole request. */
  setChoice: (id: string, ids: string[], choice: ChapterChoice) => request<void>(`${bookUrl(id)}/chapters`, json('PATCH', { ids, choice })),
  /** Sets front pages the review found: Chapters split out of them later are narrated. */
  setFrontPages: (id: string, ids: string[], choice: Exclude<ChapterChoice, 'narrate'>) =>
    request<void>(`${bookUrl(id)}/chapters`, json('PATCH', { ids, choice, openingPages: true })),
  /** Removes a Chapter with its text and audio. It cannot be undone. */
  deleteChapter: (id: string, cid: string) => request<void>(chapterUrl(id, cid), { method: 'DELETE' }),
  /** Adds the Introduction, or makes it follow the Book details again. */
  addIntroduction: (id: string, voiceName: string) => request<{ id: string }>(`${bookUrl(id)}/introduction`, json('POST', { voiceName })),
  mergeNext: (id: string, cid: string) => request<void>(`${chapterUrl(id, cid)}/merge-next`, { method: 'POST' }),
  /** Headings hidden inside the Chapters, found with a pattern (Go regexp syntax, case-insensitive). */
  scan: (id: string, pattern: string, signal?: AbortSignal) => request<ScanResult>(`${bookUrl(id)}/scan`, { ...json('POST', { pattern }), signal }),
  /** Splits many Chapters in one step; the server keeps one snapshot to undo it. */
  splitBulk: (id: string, split: BulkSplit) => request<{ created: number; skipped: number }>(`${bookUrl(id)}/split-bulk`, json('POST', split)),
  undoSplit: (id: string) => request<{ restored: number; skipped: number }>(`${bookUrl(id)}/split-bulk/undo`, { method: 'POST' }),
  /** What a Reflow would change in the Chapters named, or in all of them. Writes nothing. */
  previewReflow: (id: string, chapters: string[], signal?: AbortSignal) =>
    request<{ chapters: ReflowChapter[] }>(`${bookUrl(id)}/reflow/preview`, { ...json('POST', { chapters }), signal }),
  reflow: (id: string, chapters: ReflowChoice[]) => request<{ changed: number }>(`${bookUrl(id)}/reflow`, json('POST', { chapters })),
  undoReflow: (id: string) => request<{ restored: number; skipped: number }>(`${bookUrl(id)}/reflow`, { method: 'DELETE' }),
  splitMany: (id: string, cid: string, paragraphs: number[]) =>
    request<{ created: { id: string; title: string }[]; skipped: number }>(
      `${chapterUrl(id, cid)}/split-many`,
      json('POST', { paragraphs }),
    ),
  splitBook: (id: string, req: SplitBookRequest) =>
    request<{ books: BookSummary[] }>(`${bookUrl(id)}/split-book`, json('POST', req)),
  getChapterMarkdown: (id: string, cid: string) =>
    request<MarkdownExport>(`${chapterUrl(id, cid)}/markdown`),
  previewChapterMarkdown: (id: string, cid: string, markdown: string, signal?: AbortSignal) =>
    request<MarkdownPreview>(`${chapterUrl(id, cid)}/markdown/preview`, { ...json('POST', { markdown }), signal }),
  applyChapterMarkdown: (id: string, cid: string, base: string, markdown: string) =>
    request<OpenChapter>(`${chapterUrl(id, cid)}/markdown/apply`, json('POST', { base, markdown })),
};
