import { useEffect, useMemo, useState } from 'react';
import { booksApi, type BookSummary } from '../api/books';
import { narrationApi } from '../api/narration';
import { publishApi, type PublishStatus } from '../api/publish';
import { bookStatus } from '../lib/bookAction';

/** What the Books page adds to a row after the list is shown. Null means it could not be loaded. */
export interface BookRowStatus {
  narrated: { done: number; total: number } | null;
  published: PublishStatus['state'] | null;
}

/** Rows loaded at the same time; the others wait, so a long list does not flood the server. */
const PARALLEL = 3;

const orNull = <T,>(p: Promise<T>): Promise<T | null> => p.catch(() => null);

async function loadRow(id: string, canPublish: Promise<boolean>): Promise<BookRowStatus> {
  const [book, narration, published] = await Promise.all([
    orNull(booksApi.get(id)),
    orNull(narrationApi.get(id)),
    canPublish.then((yes) => (yes ? orNull(publishApi.status(id)) : null)),
  ]);
  let narrated: BookRowStatus['narrated'] = null;
  if (book && narration) {
    const s = bookStatus({ chapters: book.chapters, narration, voice: book.voice });
    narrated = { done: s.narrated, total: s.included };
  }
  return { narrated, published: published?.state ?? null };
}

/** Loads each Book's narration and publish state, a few rows at a time. A row is absent until its answer is in. */
export function useBookStatuses(books: BookSummary[] | null): Map<string, BookRowStatus> {
  const [rows, setRows] = useState<Map<string, BookRowStatus>>(new Map());
  // The ids and their versions, so a reload that brought nothing new asks for nothing.
  const key = useMemo(() => (books ?? []).map((b) => `${b.id}@${b.updatedAt}`).join(' '), [books]);
  useEffect(() => {
    if (!key) return;
    let gone = false;
    const waiting = key.split(' ').map((x) => x.slice(0, x.indexOf('@')));
    const canPublish = publishApi.config().then(
      (c) => c.configured,
      () => false
    );
    const work = async () => {
      for (let id = waiting.shift(); id !== undefined && !gone; id = waiting.shift()) {
        const bookId = id;
        const row = await loadRow(bookId, canPublish);
        if (!gone) setRows((prev) => new Map(prev).set(bookId, row));
      }
    };
    for (let i = 0; i < PARALLEL; i++) void work();
    return () => {
      gone = true;
    };
  }, [key]);
  return rows;
}
