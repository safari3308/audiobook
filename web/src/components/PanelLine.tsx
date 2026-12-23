import type { RefObject } from 'react';
import { ChevronUp, CircleAlert } from 'lucide-react';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import { useLingui as useI18n } from '@lingui/react';
import { useNumber } from '../hooks/useNumber';
import type { Activity, latestActivity } from '../lib/latestActivity';
import type { TtsReach } from '../lib/ttsProblem';
import { TtsState } from './TtsState';

interface Props {
  latest: ReturnType<typeof latestActivity>;
  problems: number;
  tts: TtsReach;
  /** The platform's shortcut, e.g. "Ctrl+J". */
  shortcut: string;
  onOpen: () => void;
  onShowNarration: () => void;
  /** Errors in the Console since it was last open. */
  errors?: number;
  onShowProblems: () => void;
  /** The toggle, so focus can return to it when the panel closes. */
  toggleRef: RefObject<HTMLButtonElement | null>;
}

function Says({ activity }: { activity: Activity }) {
  switch (activity.kind) {
    case 'passage':
      return <Trans>Narrating {activity.title}: passage {activity.done} of {activity.total}</Trans>;
    case 'chapter-done':
      return <Trans>Narrated {activity.title}</Trans>;
    case 'chapter-failed':
      return <Trans>Failed: {activity.title}. {activity.error}</Trans>;
    case 'cleared':
      return <Trans>Audio cleared.</Trans>;
    default:
      if (activity.state === 'running') return <Trans>Narration is running</Trans>;
      if (activity.state === 'done') return <Trans>Narration finished.</Trans>;
      if (activity.state === 'cancelled') return <Trans>Narration paused.</Trans>;
      return <Trans>Some chapters failed.</Trans>;
  }
}

/** The bottom panel while it is closed: one 30 px line with the latest narration news, the Problems and the TTS state. */
export function PanelLine({ latest, problems, errors = 0, tts, shortcut, onOpen, onShowNarration, onShowProblems, toggleRef }: Props) {
  const { t } = useLingui();
  const { i18n } = useI18n();
  const number = useNumber();
  const count = number(problems);
  const button = 'flex h-6 items-center gap-1.5 rounded px-1.5 hover:bg-surface-high focus-visible:outline focus-visible:outline-primary';
  return (
    <footer className="flex h-[30px] shrink-0 items-center gap-3 border-t border-surface-high bg-surface-low px-2 text-xs text-on-surface-variant">
      <button ref={toggleRef} type="button" aria-expanded={false} aria-label={t`Open panel`} title={t`Open panel (${shortcut})`} onClick={onOpen} className={button}>
        <ChevronUp aria-hidden="true" className="size-4" />
      </button>
      <button type="button" onClick={onShowNarration} title={t`Show Console`} className={`${button} min-w-0 flex-1`}>
        <span className="sr-only">
          <Trans>Show Console:</Trans>{' '}
        </span>
        {latest?.at ? <span className="shrink-0 font-mono text-outline">{i18n.date(latest.at, { timeStyle: 'short' })}</span> : null}
        <span className={`truncate ${latest?.activity.kind === 'chapter-failed' ? 'text-error' : ''}`}>{latest ? <Says activity={latest.activity} /> : <Trans>Nothing narrated yet.</Trans>}</span>
      </button>
      {errors > 0 ? (
        <button type="button" onClick={onShowNarration} className={`${button} shrink-0 font-semibold text-error`}>
          <CircleAlert aria-hidden="true" className="size-3.5" />
          <Plural value={errors} one="# new error" other="# new errors" />
        </button>
      ) : null}
      <button type="button" onClick={onShowProblems} title={t`Show problems`} className={`${button} shrink-0 ${problems > 0 ? 'text-error' : ''}`}>
        <Trans>Problems {count}</Trans>
      </button>
      <TtsState reach={tts} />
    </footer>
  );
}
