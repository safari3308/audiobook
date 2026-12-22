import { booksApi } from '../api/books';
import { useAsync } from './useAsync';

export const useBooks = () => useAsync(() => booksApi.list(), 'books');
export const useBook = (id: string) => useAsync(() => booksApi.get(id), `book:${id}`, { keep: true });
export const useChapter = (id: string, cid: string) => useAsync(() => booksApi.chapter(id, cid), `chapter:${id}:${cid}`);
