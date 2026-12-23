import type { MouseEvent, ReactNode, RefObject } from 'react';
import { ArrowLeft, ChevronDown, Mic, Pause } from 'lucide-react';
import { Link } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { useNumber } from '../hooks/useNumber';
import type { BookAction, BookStatus } from '../lib/bookAction';
import { Menu, type MenuAction } from './Menu';
import { SignOutButton } from './SignOutButton';
import { ProgressBar } from './ProgressBar';

/** Id of the text that says why narration is unavailable; every narration button points to it. */
export const NARRATE_REASON_ID = 'narrate-reason';

interface Props {
  title: string;
  status: BookStatus;
  /** False until the narration state is known: the numbers would be wrong. */
  loaded: boolean;
  /** Why narration cannot start now; empty when it can. Pause is never blocked. */
  blocked: string;
  /** Show that reason on the bar. When false the bar already says it in another way, and only screen readers get it. */
  showBlocked: boolean;
  /** A request of the primary button is in flight. */
  busy: boolean;
  voiceLabel: string;
  speed: number;
  /** The TTS service does not offer the saved voice. */
  voiceUnavailable?: boolean;
  voiceOpen: boolean;
  onVoice: () => void;
  voiceButton: RefObject<HTMLButtonElement | null>;
  /** The voice popover, while it is open. */
  voicePopover: ReactNode;
  onAction: (action: BookAction) => void;
  onShowOutdated: () => void;
  /** The author leaves for the Books page; preventing the default stops it. */
  onLeave: (e: MouseEvent) => void;
  menu: () => MenuAction[];
  /** Asks about unsaved Book details before signing out. */
  signOutGuard?: (then: () => void) => boolean;
  menuButton: RefObject<HTMLButtonElement | null>;
}

/** The bar on top of the Book page: progress, voice, the one primary action and everything else in a menu. */
export function BookActionBar(p: Props) {
  const { t } = useLingui();
  const number = useNumber();
  const { action, included, narrated, outdated } = p.status;
  const labels: Record<BookAction, string> = {
    pause: t`Pause`,
    'choose-voice': t`Choose a voice`,
    resume: t`Resume`,
    narrate: t`Narrate remaining`,
    publish: t`Publish`,
  };
  const off = p.busy || ((action === 'resume' || action === 'narrate') && p.blocked !== '');
  const done = number(narrated);
  const total = number(included);
  const outdatedCount = number(outdated.length);
  return (
    <header className="relative z-30 flex h-14 shrink-0 items-center gap-3 border-b border-surface-high bg-background px-3">
      <Link to="/" onClick={p.onLeave} aria-label={t`All books`} title={t`All books`} className="flex size-9 shrink-0 items-center justify-center rounded-lg text-primary hover:bg-surface-high">
        <ArrowLeft aria-hidden="true" className="size-5" />
      </Link>
      <h2 title={p.title} className={`min-w-0 truncate text-lg font-semibold ${p.showBlocked && p.blocked ? 'max-w-40 xl:max-w-[40%]' : ''}`}>
        {p.title}
      </h2>
      {/* Takes the room that is left. The reason adds no width of its own, so a long one is cut and never pushes. */}
      <div className="grid min-w-fit flex-1 gap-0.5 whitespace-nowrap text-sm text-on-surface-variant">
        {p.loaded ? (
          <div className="flex items-center gap-2">
            <p>{action === 'pause' ? <Trans>Narrating {done} of {total}</Trans> : <Trans>{done} of {total} narrated</Trans>}</p>
            <ProgressBar value={narrated} max={included} label={t`Chapters narrated`} />
            {outdated.length > 0 ? (
              <button type="button" onClick={p.onShowOutdated} title={t`Show the outdated chapters`} className="rounded px-1 text-primary underline underline-offset-2 hover:bg-surface-high">
                <Trans>{outdatedCount} outdated</Trans>
              </button>
            ) : null}
          </div>
        ) : null}
        <p id={NARRATE_REASON_ID} title={p.showBlocked ? p.blocked || undefined : undefined} className={p.showBlocked && p.blocked ? 'w-0 min-w-full truncate text-xs text-primary' : 'sr-only'}>
          {p.blocked}
        </p>
      </div>
      <div className="ml-auto flex shrink-0 items-center gap-2">
        <div className="relative">
          <button
            ref={p.voiceButton}
            type="button"
            aria-haspopup="dialog"
            aria-expanded={p.voiceOpen}
            title={p.voiceLabel ? t`Narrator voice: ${p.voiceLabel}` : t`Narrator voice`}
            onClick={p.onVoice}
            className="flex min-h-9 items-center gap-2 rounded-lg border border-surface-highest bg-surface-low px-3 text-sm hover:bg-surface-high"
          >
            <Mic aria-hidden="true" className="size-4 shrink-0 text-primary" />
            <span className="sr-only">
              <Trans>Narrator voice</Trans>
            </span>
            {p.voiceLabel ? (
              <>
                <span className={`max-w-36 truncate ${p.voiceUnavailable ? 'text-error line-through' : ''}`}>{p.voiceLabel}</span>
                {p.voiceUnavailable ? (
                  <span className="sr-only">
                    <Trans>Not available now</Trans>
                  </span>
                ) : null}
                <span>· {p.speed.toFixed(2)}×</span>
              </>
            ) : (
              <Trans>No voice</Trans>
            )}
            <ChevronDown aria-hidden="true" className="size-4 shrink-0" />
          </button>
          {p.voicePopover}
        </div>
        <button
          type="button"
          aria-disabled={off}
          aria-describedby={p.blocked && !p.busy && off ? NARRATE_REASON_ID : undefined}
          onClick={(e) => {
            // The button changes its meaning when a job starts: the second half of a double click must not pause it.
            if (!off && e.detail < 2) p.onAction(action);
          }}
          className="flex min-h-9 items-center gap-2 rounded-lg bg-accent px-4 text-sm font-semibold text-on-primary aria-disabled:cursor-not-allowed aria-disabled:opacity-50"
        >
          {action === 'pause' ? <Pause aria-hidden="true" className="size-4" /> : null}
          {labels[action]}
        </button>
        <Menu label={t`Book actions`} actions={p.menu} buttonRef={p.menuButton} />
        <SignOutButton guard={p.signOutGuard} />
      </div>
    </header>
  );
}
