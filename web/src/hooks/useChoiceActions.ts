import { useLingui } from '@lingui/react/macro';
import type { MenuAction } from '../components/Menu';
import { CHAPTER_CHOICES, type ChapterChoice } from '../lib/chapterChoice';

/**
 * The menu items that set a choice, for one Chapter or many. `used` says why an item does nothing: every Chapter
 * it would change has that choice already.
 */
export function useChoiceActions() {
  const { t } = useLingui();
  const labels: Record<ChapterChoice, string> = { narrate: t`Set to Narrate`, text: t`Set to Text only`, leaveOut: t`Set to Leave out` };
  return (used: (choice: ChapterChoice) => string | undefined, onSelect: (choice: ChapterChoice) => void): MenuAction[] =>
    CHAPTER_CHOICES.map((choice) => ({ id: `choice-${choice}`, label: labels[choice], reason: used(choice), onSelect: () => onSelect(choice) }));
}
