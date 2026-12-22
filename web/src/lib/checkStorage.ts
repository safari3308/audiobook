import type { Choice } from './chapterCheck';
import { noFrontChoices, type FrontChoices } from './frontPages';
import { DEFAULT_NUMBER_PATTERN } from './chapterGaps';

/** What this browser remembers about the Chapter Check of a Book. A blocked storage only loses the memory. */
const patternKey = (bookId: string) => `audiobook.numberPattern.${bookId}`;
const answerKey = (bookId: string) => `audiobook.chapterCheck.${bookId}`;
const choicesKey = (bookId: string) => `audiobook.headingChoices.${bookId}`;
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

export interface SavedChoices {
  headings: Choice[];
  /** Whether the opening pages are excluded; null for what is proposed. */
  openingExcluded: boolean | null;
  /** The ticks the author changed in the front pages. */
  front: FrontChoices;
}

/** The choices of a review that is not finished, kept for this browser tab like the title. */
export const loadChoices = (bookId: string): SavedChoices => {
  const saved = quietly(() => JSON.parse(sessionStorage.getItem(choicesKey(bookId)) ?? 'null') as SavedChoices | null, null);
  return { headings: Array.isArray(saved?.headings) ? saved.headings : [], openingExcluded: saved?.openingExcluded ?? null, front: { ...noFrontChoices, ...saved?.front } };
};
export const saveChoices = (bookId: string, choices: SavedChoices) => quietly(() => sessionStorage.setItem(choicesKey(bookId), JSON.stringify(choices)), undefined);
