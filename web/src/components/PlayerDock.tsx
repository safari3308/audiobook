import { useState } from 'react';
import { useMatch } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import { useListening, useOnSessionPage } from '../hooks/useListeningSession';
import { loadSpeed } from '../hooks/usePlayer';
import { audioSummary, hasAudio, nextAudio, previousAudio } from '../lib/audioChapters';
import { endListening, setFollowing } from '../lib/listeningSession';
import { AudioEndsHere } from './AudioEndsHere';
import { PlaybackError } from './PlaybackError';
import { PlayerBar } from './PlayerBar';
import { PlayerControls } from './PlayerControls';
import { PlayerSheet } from './PlayerSheet';
import { ConflictDialog, ResumeBanner } from './ProgressPrompts';
import { TimerControls } from './TimerControls';

/**
 * What shows the Listening Session at the bottom of every page: the question about another device, the resume
 * banner, "Jump to current", the player bar and its sheet. Each part reads only what it shows.
 */
export function PlayerDock() {
  const page = useMatch('/books/:id/chapters/:cid')?.params;
  const manifest = useListening((s) => s.session?.manifest ?? null);
  const asking = useListening((s) => Boolean(s.view?.conflict));
  // Lives here, so that another Chapter does not close the sheet.
  const [open, setOpen] = useState(false);
  // The question needs the Listener. The sheet also closes when the address is no longer a Chapter of this Book.
  const here = manifest !== null && page?.id === manifest.id && manifest.chapters.some((c) => c.id === page.cid && hasAudio(c));
  if (open && (asking || !here)) setOpen(false);
  return (
    <>
      {/* The column lets taps through to the text; only what is in it takes them. */}
      <div className="mx-auto grid max-h-[50dvh] min-h-0 w-full max-w-3xl shrink gap-2 overflow-y-auto px-4 pb-2 empty:hidden">
        <Question />
        <Resume />
        <JumpToCurrent />
        <EndsHere />
      </div>
      <Bar onOpen={() => setOpen(true)} />
      {open ? (
        <PlayerSheet onClose={() => setOpen(false)}>
          <FullPlayer />
        </PlayerSheet>
      ) : null}
    </>
  );
}

function Question() {
  const manifest = useListening((s) => s.session?.manifest ?? null);
  const conflict = useListening((s) => s.view?.conflict ?? null);
  const actions = useListening((s) => s.view?.actions ?? null);
  if (!manifest || !conflict) return null;
  return (
    <div className="pointer-events-auto mx-auto w-full max-w-md">
      <ConflictDialog manifest={manifest} current={conflict} onJump={(place) => actions?.jumpThere(place)} onKeep={() => actions?.keepMine()} />
    </div>
  );
}

function Resume() {
  const onPage = useOnSessionPage();
  const manifest = useListening((s) => s.session?.manifest ?? null);
  const offer = useListening((s) => (s.view?.playing ? null : (s.view?.offer ?? null)));
  const actions = useListening((s) => s.view?.actions ?? null);
  if (!onPage || !manifest || !offer) return null;
  return (
    <div className="pointer-events-auto">
      <ResumeBanner manifest={manifest} offer={offer} onResume={(place) => actions?.resume(place)} onDismiss={() => actions?.dismissOffer()} />
    </div>
  );
}

function JumpToCurrent() {
  const onPage = useOnSessionPage();
  const away = useListening((s) => !s.following && Boolean(s.view?.activeId));
  if (!onPage || !away) return null;
  return (
    <button
      type="button"
      onClick={() => setFollowing(true)}
      className="pointer-events-auto min-h-12 justify-self-end rounded-full bg-accent px-4 text-sm font-semibold text-on-primary shadow-lg"
    >
      <Trans>Jump to current</Trans>
    </button>
  );
}

function EndsHere() {
  const bookPage = useMatch('/books/:id')?.params.id;
  const reading = useMatch('/reading') !== null;
  const session = useListening((s) => s.session);
  const shown = useListening((s) => Boolean(s.view?.endsHere));
  if (!shown || !session) return null;
  // The Book's page and the Reading tab say it themselves for the last Chapter with audio.
  const { endsForNow } = audioSummary(session.manifest.chapters);
  const last = endsForNow && nextAudio(session.manifest.chapters, session.chapter.id) === undefined;
  if (last && (reading || bookPage === session.manifest.id)) return null;
  return (
    <div className="pointer-events-auto rounded-xl bg-surface-high px-4 py-2 shadow-lg">
      <AudioEndsHere />
    </div>
  );
}

function Bar({ onOpen }: { onOpen: () => void }) {
  const onPage = useOnSessionPage();
  const session = useListening((s) => s.session);
  const played = useListening((s) => s.played);
  const playing = useListening((s) => s.view?.playing ?? false);
  const loading = useListening((s) => s.view?.loading ?? true);
  const time = useListening((s) => s.view?.time ?? 0);
  const duration = useListening((s) => s.view?.duration ?? 0);
  const failed = useListening((s) => Boolean(s.view?.error));
  const unreachable = useListening((s) => Boolean(s.view?.failure?.unreachable));
  const stoppedBy = useListening((s) => s.view?.stoppedBy ?? null);
  const actions = useListening((s) => s.view?.actions ?? null);
  // Never audio without a way to stop it: a session that goes along shows the bar, whatever else is wrong.
  if (!session || !(onPage || played)) return null;
  const common = { playing, loading, time, duration, failed, unreachable, stoppedBy, onToggle: () => actions?.toggle() };
  if (onPage) return <PlayerBar {...common} onSkip={(delta) => actions?.skip(delta)} onOpen={onOpen} />;
  return (
    <PlayerBar
      {...common}
      to={`/books/${session.manifest.id}/chapters/${session.chapter.id}`}
      chapterTitle={session.chapter.title}
      bookTitle={session.manifest.title}
      onClose={() => {
        // Without actions there is nothing to save yet.
        if (actions) actions.close();
        else endListening();
        // The button is gone with the bar.
        document.querySelector('main')?.focus({ preventScroll: true });
      }}
    />
  );
}

function FullPlayer() {
  const session = useListening((s) => s.session);
  const playing = useListening((s) => s.view?.playing ?? false);
  const loading = useListening((s) => s.view?.loading ?? true);
  const time = useListening((s) => s.view?.time ?? 0);
  const duration = useListening((s) => s.view?.duration ?? 0);
  const speed = useListening((s) => s.view?.speed ?? loadSpeed());
  const failed = useListening((s) => Boolean(s.view?.error));
  const failure = useListening((s) => s.view?.failure ?? null);
  const sleep = useListening((s) => s.view?.sleep ?? null);
  const secondsLeft = useListening((s) => s.view?.secondsLeft ?? 0);
  const stoppedBy = useListening((s) => s.view?.stoppedBy ?? null);
  const actions = useListening((s) => s.view?.actions ?? null);
  if (!session) return null;
  const { chapters } = session.manifest;
  return (
    <>
      <p className="text-lg font-semibold leading-tight">{session.chapter.title}</p>
      {failed ? <PlaybackError failure={failure} className="text-sm" /> : null}
      <PlayerControls
        playing={playing}
        loading={loading}
        time={time}
        duration={duration}
        speed={speed}
        hasPrevious={previousAudio(chapters, session.chapter.id) !== undefined}
        hasNext={nextAudio(chapters, session.chapter.id) !== undefined}
        onToggle={() => actions?.toggle()}
        onSeek={(t) => actions?.seekTo(t)}
        onSkip={(delta) => actions?.skip(delta)}
        onSpeed={(value) => actions?.setSpeed(value)}
        onPrevious={() => actions?.previous()}
        onNext={() => actions?.next()}
      />
      <TimerControls sleep={sleep} secondsLeft={secondsLeft} stoppedBy={stoppedBy} onChange={(choice) => actions?.startSleep(choice)} />
    </>
  );
}
