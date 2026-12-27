import type { BookDetail, ChapterStat, Contributor, FrontDetail, FrontField, FrontPages, MetadataInput } from '../api/books';

/** The ticks the author changed; anything else keeps what is proposed. */
export interface FrontChoices {
  pages: Record<string, boolean>;
  details: Record<string, boolean>;
}

export const noFrontChoices: FrontChoices = { pages: {}, details: {} };

export interface PageRow {
  id: string;
  title: string;
  kind: 'contents' | 'information';
  snippet: string;
  ads: string[];
  prose: boolean;
  /** What ticking the page does: a page with real text stays published. */
  choice: 'text' | 'leaveOut';
  ticked: boolean;
}

export interface DetailRow {
  key: string;
  field: FrontField;
  value: string;
  /** What the Book says now; empty when nothing. */
  present: string;
  ticked: boolean;
  flagged: boolean;
  mixed: boolean;
  /** The Chapter it was read from; empty for a title cleaned of a converter's mark. */
  chapterTitle: string;
}

export interface Front {
  pages: PageRow[];
  details: DetailRow[];
  /** How many front pages the notice offers. */
  offered: number;
}

type Book = Pick<BookDetail, 'title' | 'author' | 'language' | 'contributors' | 'credits'>;

const fold = (s: string) => s.normalize('NFC').trim().toLowerCase();
/** A field that holds one value: ticking one proposal unticks the others. */
const single = (field: FrontField) => field === 'title' || field === 'author';

const CONVERTER_MARK = /\s*[-–—|:,([{]*\s*(?:(?:file\s+)?(?:was\s+)?)created with\b.*$/i;

/** The title without the mark of the program that made the file, or null when it has none. */
export function cleanTitle(title: string): string | null {
  const cleaned = title.replace(CONVERTER_MARK, '').trim();
  return cleaned !== '' && cleaned !== title.trim() ? cleaned : null;
}

const roleOf = { translator: 'trl', editor: 'edt' } as const;

function presentValue(book: Book, field: FrontField): string {
  if (field === 'title') return book.title;
  if (field === 'author') return book.author;
  if (field === 'source') return book.credits;
  return (book.contributors ?? []).filter((c) => c.role === roleOf[field]).map((c) => c.name).join(', ');
}

/** Whether the Book already says this, so there is nothing to propose. */
function known(book: Book, field: FrontField, value: string): boolean {
  if (field === 'source') return fold(book.credits).includes(fold(value));
  if (field === 'translator' || field === 'editor') return (book.contributors ?? []).some((c) => c.role === roleOf[field] && fold(c.name) === fold(value));
  return fold(presentValue(book, field)) === fold(value);
}

const detailKey = (d: Pick<FrontDetail, 'field' | 'value'>) => `${d.field}|${d.value}`;

/** The front pages as the review shows them, with the author's choices applied. */
export function buildFront(found: FrontPages | undefined, chapters: ChapterStat[], book: Book, choices: FrontChoices): Front {
  const byId = new Map(chapters.map((c) => [c.id, c]));
  const pages = (found?.pages ?? []).flatMap((p): PageRow[] => {
    const chapter = byId.get(p.id);
    if (!chapter || chapter.excluded) return [];
    return [{ id: p.id, title: chapter.title, kind: p.kind, snippet: p.snippet, ads: p.ads ?? [], prose: p.prose === true, choice: p.prose ? 'text' : 'leaveOut', ticked: choices.pages[p.id] ?? !p.prose }];
  });

  const details: DetailRow[] = [];
  const seen = new Set<string>();
  const proposed = new Set<FrontField>();
  let ticked = 0;
  const add = (field: FrontField, value: string, flagged: boolean, chapterTitle: string, mixed = false, never = false) => {
    const key = detailKey({ field, value });
    if (seen.has(key) || known(book, field, value)) return;
    seen.add(key);
    const present = presentValue(book, field);
    const byDefault = !never && !flagged && !mixed && present.trim() === '' && !(single(field) && proposed.has(field));
    if (byDefault) {
      proposed.add(field);
      ticked++;
    }
    details.push({ key, field, value, present, flagged, mixed, chapterTitle, ticked: choices.details[key] ?? byDefault });
  };
  const cleaned = cleanTitle(book.title);
  if (cleaned !== null) add('title', cleaned, false, '', false, true);
  for (const d of found?.details ?? []) {
    const chapter = byId.get(d.chapter);
    if (chapter) add(d.field, d.value, d.flagged === true, chapter.title, d.mixed === true);
  }
  return { pages, details, offered: pages.length > 0 ? pages.length : ticked > 0 ? 1 : 0 };
}

/** Ticks or unticks one detail; for a title or an author only one stays ticked. */
export function chooseDetail(choices: FrontChoices, rows: DetailRow[], row: DetailRow, on: boolean): FrontChoices {
  const details = { ...choices.details, [row.key]: on };
  if (on && single(row.field)) for (const other of rows) if (other.field === row.field && other.key !== row.key) details[other.key] = false;
  return { ...choices, details };
}

/** The Book details with the ticked lines added; null when none is ticked. */
export function applyDetails(book: Book, rows: DetailRow[]): MetadataInput | null {
  const chosen = rows.filter((r) => r.ticked);
  if (chosen.length === 0) return null;
  const contributors: Contributor[] = [...(book.contributors ?? [])];
  const source = book.language === 'vi' ? 'Nguồn' : 'Source';
  const credits = book.credits ? [book.credits] : [];
  let { title, author } = book;
  for (const r of chosen) {
    if (r.field === 'title') title = r.value;
    else if (r.field === 'author') author = r.value;
    else if (r.field === 'source') credits.push(`${source}: ${r.value}`);
    else contributors.push({ name: r.value, role: roleOf[r.field] });
  }
  return { title, author, language: book.language, contributors, credits: credits.join('\n') };
}
