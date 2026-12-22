import { booksApi } from '../api/books';
import { paragraphText } from '../lib/chapterSearch';
import { useAsync } from './useAsync';

/**
 * The text of one paragraph of a Chapter, or null while it loads. The Chapter is loaded once and again when `version`
 * changes. Without a Chapter nothing is loaded.
 */
export function useParagraphText(bookId: string, chapterId: string | undefined, paragraph: number, version: string) {
  const key = `${bookId}:${chapterId ?? ''}:${version}`;
  const loaded = useAsync(async () => ({ key, paragraphs: chapterId ? (await booksApi.chapter(bookId, chapterId)).paragraphs : [] }), key);
  if (loaded.status === 'error') return { text: null, error: loaded.message };
  if (loaded.status === 'loading' || loaded.data.key !== key) return { text: null, error: '' };
  const found = loaded.data.paragraphs[paragraph];
  return { text: found ? paragraphText(found) : '', error: '' };
}
