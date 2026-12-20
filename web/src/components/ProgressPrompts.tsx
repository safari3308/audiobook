import { Trans, useLingui } from '@lingui/react/macro';
import type { PublishedManifest } from '../api/library';
import type { Place, Progress } from '../api/progress';
import type { Offer } from '../hooks/useProgress';
import { formatClock, partOffsets } from '../lib/playback';

/** "Chapter title, 12:30" for a stored place. */
export function describePlace(manifest: PublishedManifest, place: Place): string {
  const chapter = manifest.chapters.find((c) => c.id === place.chapterId);
  if (!chapter) return formatClock(place.offset);
  const i = Math.max(0, chapter.parts.findIndex((p) => p.index === place.part));
  return `${chapter.title}, ${formatClock((partOffsets(chapter.parts)[i] ?? 0) + place.offset)}`;
}

const samePlace = (a: Place, b: Place) => a.chapterId === b.chapterId && a.part === b.part && Math.abs(a.offset - b.offset) < 5;

interface BannerProps {
  manifest: PublishedManifest;
  offer: Offer;
  onResume: (place: Place) => void;
  onDismiss: () => void;
}

/** Offers to continue: where the Listener last touched the app first, then where audio stopped. */
export function ResumeBanner({ manifest, offer, onResume, onDismiss }: BannerProps) {
  const { t } = useLingui();
  const { interaction, stopped } = offer;
  const showStopped = stopped && !(interaction && samePlace(stopped, interaction));
  return (
    <section aria-label={t`Resume`} className="grid gap-3 rounded-2xl bg-surface-low p-4">
      {interaction ? (
        <button type="button" onClick={() => onResume(interaction)} className="grid min-h-11 gap-0.5 rounded-xl bg-accent px-4 py-2 text-left text-on-primary">
          <span className="text-xs">{showStopped ? <Trans>Where you last touched the app</Trans> : <Trans>Continue where you left off</Trans>}</span>
          <span className="font-semibold">{describePlace(manifest, interaction)}</span>
        </button>
      ) : null}
      {showStopped ? (
        <button type="button" onClick={() => onResume(stopped)} className="grid min-h-11 gap-0.5 rounded-xl bg-surface-high px-4 py-2 text-left">
          <span className="text-xs text-on-surface-variant">
            <Trans>Where the audio stopped</Trans>
          </span>
          <span className="font-semibold">{describePlace(manifest, stopped)}</span>
        </button>
      ) : null}
      <button type="button" onClick={onDismiss} className="min-h-11 text-sm text-on-surface-variant">
        <Trans>Start from here instead</Trans>
      </button>
    </section>
  );
}

interface ConflictProps {
  manifest: PublishedManifest;
  current: Progress;
  onJump: () => void;
  onKeep: () => void;
}

/** Another device has moved on. Nothing is saved until the Listener chooses. */
export function ConflictDialog({ manifest, current, onJump, onKeep }: ConflictProps) {
  const there = current.interaction ?? current.stopped;
  return (
    <div role="alertdialog" aria-labelledby="conflict-title" className="fixed inset-x-4 bottom-24 z-10 mx-auto grid max-w-md gap-3 rounded-2xl bg-surface-high p-4 shadow-lg">
      <h3 id="conflict-title" className="font-semibold">
        <Trans>You listened further on another device</Trans>
      </h3>
      <p className="text-sm text-on-surface-variant">
        {there ? (
          <Trans>
            {current.device} is at {describePlace(manifest, there)}.
          </Trans>
        ) : null}
      </p>
      <div className="flex flex-wrap gap-2">
        <button type="button" onClick={onJump} className="min-h-11 flex-1 rounded-full bg-accent px-4 font-semibold text-on-primary">
          <Trans>Jump there</Trans>
        </button>
        <button type="button" onClick={onKeep} className="min-h-11 flex-1 rounded-full bg-surface-low px-4">
          <Trans>Keep my place</Trans>
        </button>
      </div>
    </div>
  );
}
