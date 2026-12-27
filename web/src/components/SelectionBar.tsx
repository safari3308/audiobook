import { X } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import { useChoiceActions } from '../hooks/useChoiceActions';
import { useNumber } from '../hooks/useNumber';
import type { ChapterChoice } from '../lib/chapterChoice';
import { NARRATE_REASON_ID } from './BookActionBar';
import { iconButton, Menu } from './Menu';

interface Props {
  count: number;
  /** How many of them have each choice; Narrate skips those not set to Narrate. */
  chosen: Record<ChapterChoice, number>;
  /** A selected Chapter has audio, which narrating replaces. */
  again: boolean;
  /** Why narration cannot start; empty when it can. */
  blocked: string;
  onNarrate: () => void;
  onChoice: (choice: ChapterChoice) => void;
  onClear: () => void;
}

/** What can be done with the selected Chapters. It takes the place of the search row while something is selected. */
export function SelectionBar({ count, chosen, again, blocked, onNarrate, onChoice, onClear }: Props) {
  const { t } = useLingui();
  const number = useNumber();
  const n = number(count);
  const choiceActions = useChoiceActions();
  const silent = count - chosen.narrate;
  const skipped = number(silent);
  const none = chosen.narrate === 0;
  const off = blocked !== '' || none;
  return (
    <div role="group" aria-label={t`Selected chapters`} className="grid gap-1">
      <div className="flex h-9 items-center gap-1">
        {/* Beside the head checkbox the number says it: the narrow column has no room for the words next to the buttons. */}
        <p role="status" title={t`${n} selected`} className="min-w-0 flex-1 truncate px-1 text-sm">
          <span aria-hidden="true">{n}</span>
          <span className="sr-only">
            <Trans>{n} selected</Trans>
          </span>
        </p>
        <button
          type="button"
          aria-disabled={off}
          title={blocked || undefined}
          aria-describedby={silent > 0 ? 'selection-skips' : blocked ? NARRATE_REASON_ID : undefined}
          onClick={() => !off && onNarrate()}
          className="min-h-8 shrink-0 rounded-lg bg-accent px-3 text-sm font-semibold text-on-primary aria-disabled:cursor-not-allowed aria-disabled:opacity-50"
        >
          {again ? <Trans>Narrate again</Trans> : <Trans>Narrate</Trans>}
        </button>
        <Menu
          label={t`More actions for the selected chapters`}
          actions={() => choiceActions((choice) => (chosen[choice] === count ? t`All selected chapters have this choice` : undefined), onChoice)}
        />
        <button type="button" aria-label={t`Clear selection`} title={t`Clear selection`} onClick={onClear} className={iconButton}>
          <X aria-hidden="true" className="size-4" />
        </button>
      </div>
      {silent > 0 ? (
        <p id="selection-skips" className="px-1 text-xs text-on-surface-variant">
          {none ? <Trans>Only chapters set to Narrate are narrated.</Trans> : <Trans>Chapters not set to Narrate are skipped when narrating: {skipped}</Trans>}
        </p>
      ) : null}
    </div>
  );
}
