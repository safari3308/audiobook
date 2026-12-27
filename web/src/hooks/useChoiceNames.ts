import { useLingui } from '@lingui/react/macro';
import type { ChapterChoice } from '../lib/chapterChoice';

/** The names of the choices, as rows, filters and results say them. */
export function useChoiceNames(): Record<ChapterChoice, string> {
  const { t } = useLingui();
  return { narrate: t`Narrate`, text: t`Text only`, leaveOut: t`Leave out` };
}
