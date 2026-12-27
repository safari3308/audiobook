/** What the author wants done with a Chapter: narrate and publish it, publish its text, or neither. */
export type ChapterChoice = 'narrate' | 'text' | 'leaveOut';

export const CHAPTER_CHOICES: readonly ChapterChoice[] = ['narrate', 'text', 'leaveOut'];

/** How a Chapter keeps its choice (ADR-0013): `textOnly` says something only together with `excluded`. */
export interface ChoiceFlags {
  excluded: boolean;
  textOnly?: boolean;
}

export function choiceOf({ excluded, textOnly }: ChoiceFlags): ChapterChoice {
  if (!excluded) return 'narrate';
  return textOnly ? 'text' : 'leaveOut';
}
