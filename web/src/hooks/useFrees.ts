import { publishApi, type Freed } from '../api/publish';
import { useAsync } from './useAsync';

const NOTHING: Freed[] = [];

/** What an unpublish of the Book gives back; empty until Hosting has said it, and when it cannot. */
export function useFrees(bookId: string): Freed[] {
  const state = useAsync(() => publishApi.frees(bookId), `frees:${bookId}`);
  return state.status === 'ready' ? state.data.frees : NOTHING;
}
