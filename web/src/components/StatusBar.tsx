import { useEffect, useRef, type RefObject } from 'react';
import { useLingui } from '@lingui/react/macro';
import { Plural, Trans } from '@lingui/react/macro';

export type StudioStatus = 'loading' | 'ready' | 'error';
export type TtsReach = 'checking' | 'reachable' | 'unreachable';

interface Props {
  studio: StudioStatus;
  tts: TtsReach;
  /** Chapters finished and planned while a narration job runs; null otherwise. */
  job: { done: number; total: number } | null;
  /** Opens the panel on the Narration tab, so a running job is reachable from any tab or with the panel closed. */
  onShowNarration: () => void;
  /** Stops the running job; the button is shown only while `job` is set. */
  onPause: () => void;
  /** A pause request is in flight. */
  pausing?: boolean;
  /** Problems found; with the panel closed this is how the author sees and opens them. */
  problems: number;
  onShowProblems: () => void;
  /** The platform's shortcut, e.g. "Ctrl+J". */
  shortcut: string;
  panelOpen: boolean;
  onTogglePanel: () => void;
  /** The toggle button, so focus can return to it when the panel closes. */
  toggleRef?: RefObject<HTMLButtonElement | null>;
}

function Dot({ className }: { className: string }) {
  return <span aria-hidden="true" className={`size-1.5 rounded-full ${className}`} />;
}

/** The 24 px bar under the workspace: Studio and TTS status, a running job, and the panel key hint. */
export function StatusBar({ studio, tts, job, onShowNarration, onPause, pausing = false, problems, onShowProblems, shortcut, panelOpen, onTogglePanel, toggleRef }: Props) {
  const { t } = useLingui();
  const jobActive = job !== null;
  // The job buttons vanish when the job ends (by itself, after Pause, or after a reload): focus must not fall to the page.
  const hadFocus = useRef(false);
  useEffect(() => {
    if (jobActive) return;
    const active = document.activeElement;
    if (hadFocus.current && (!active || active === document.body)) toggleRef?.current?.focus();
    hadFocus.current = false;
  }, [jobActive, toggleRef]);
  return (
    <footer className="flex h-6 shrink-0 items-center gap-4 border-t border-surface-high bg-surface-low px-3 font-mono text-xs text-on-surface-variant">
      <p role="status" className="flex items-center gap-1.5">
        <Dot className={studio === 'ready' ? 'bg-accent' : studio === 'error' ? 'bg-error' : 'bg-outline'} />
        {studio === 'ready' ? <Trans>Studio ready</Trans> : studio === 'error' ? <Trans>Studio unavailable</Trans> : <Trans>Connecting to Studio…</Trans>}
      </p>
      <p role="status" className="flex items-center gap-1.5">
        <Dot className={tts === 'reachable' ? 'bg-sky-400' : tts === 'unreachable' ? 'bg-error' : 'bg-outline'} />
        {tts === 'reachable' ? <Trans>TTS reachable</Trans> : tts === 'unreachable' ? <Trans>TTS not reachable</Trans> : <Trans>Checking TTS…</Trans>}
      </p>
      {job ? (
        <span
          className="contents"
          onFocus={() => {
            hadFocus.current = true;
          }}
          onBlur={(e) => {
            // Focus that goes to another control is no longer ours; a null target is the buttons being removed.
            if (e.relatedTarget) hadFocus.current = false;
          }}
        >
          <button type="button" aria-label={t`Show narration: narrating ${job.done} of ${job.total} chapters`} onClick={onShowNarration} className="flex items-center gap-1.5 rounded px-1.5 text-primary hover:bg-surface-high focus-visible:outline focus-visible:outline-primary">
            <Dot className="bg-primary" />
            <Trans>Narrating {job.done} of {job.total} chapters</Trans>
          </button>
          <button type="button" disabled={pausing} onClick={onPause} className="rounded px-1.5 hover:bg-surface-high focus-visible:outline focus-visible:outline-primary disabled:opacity-50">
            <Trans>Pause narration</Trans>
          </button>
        </span>
      ) : null}
      {problems > 0 ? (
        <button type="button" onClick={onShowProblems} className="rounded px-1.5 text-error hover:bg-surface-high focus-visible:outline focus-visible:outline-primary">
          <Plural value={problems} one="# problem" other="# problems" />
        </button>
      ) : null}
      <button
        ref={toggleRef}
        type="button"
        aria-pressed={panelOpen}
        onClick={onTogglePanel}
        className="ml-auto rounded px-1.5 hover:bg-surface-high focus-visible:outline focus-visible:outline-primary"
      >
        <Trans>{shortcut} panel</Trans>
      </button>
    </footer>
  );
}
