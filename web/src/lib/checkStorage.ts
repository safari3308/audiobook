import { DEFAULT_NUMBER_PATTERN } from './chapterGaps';

/** What this browser remembers about the Chapter Check of a Book. A blocked storage only loses the memory. */
const patternKey = (bookId: string) => `audiobook.numberPattern.${bookId}`;
const answerKey = (bookId: string) => `audiobook.chapterCheck.${bookId}`;
const titleKey = (bookId: string) => `audiobook.openingTitle.${bookId}`;

function quietly<T>(action: () => T, otherwise: T): T {
  try {
    return action();
  } catch {
    return otherwise;
  }
}

export const loadPattern = (bookId: string): string => quietly(() => localStorage.getItem(patternKey(bookId)), null) ?? DEFAULT_NUMBER_PATTERN;
export const savePattern = (bookId: string, pattern: string) => quietly(() => localStorage.setItem(patternKey(bookId), pattern), undefined);

/** Whether the author dismissed the notice of this Book or split its Chapters. */
export const isAnswered = (bookId: string): boolean => quietly(() => localStorage.getItem(answerKey(bookId)) !== null, false);
export const saveAnswer = (bookId: string) => quietly(() => localStorage.setItem(answerKey(bookId), 'done'), undefined);

/** The title typed for the opening pages, kept for this browser tab until the split so that leaving does not lose it. */
export const loadOpeningTitle = (bookId: string): string | null => quietly(() => sessionStorage.getItem(titleKey(bookId)), null);
export const saveOpeningTitle = (bookId: string, title: string | null) =>
  quietly(() => (title === null ? sessionStorage.removeItem(titleKey(bookId)) : sessionStorage.setItem(titleKey(bookId), title)), undefined);
