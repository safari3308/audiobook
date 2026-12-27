import type { ReactNode } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { PublishedManifest } from '../api/library';
import type { Place, Progress } from '../api/progress';
import type { Offer } from '../hooks/useProgress';
import { countingPlace, locatePlace } from '../lib/place';
import { formatClock } from '../lib/playback';

/** "Chapter title, 12:30" for a stored place. */
export function describePlace(manifest: PublishedManifest, place: Place): string {
  const at = locatePlace(manifest, place);
  return at ? `${at.chapterTitle}, ${formatClock(at.chapterSeconds)}` : formatClock(place.offset);
}

const samePlace = (a: Place, b: Place) => a.chapterId === b.chapterId && a.part === b.part && Math.abs(a.offset - b.offset) < 5;

interface PlaceButtonProps {
  label: ReactNode;
  place: string;
  primary?: boolean;
  /** Background of a button that is not the primary one. */
  other?: string;
  onClick: () => void;
}

function PlaceButton({ label, place, primary, other = 'bg-surface-high', onClick }: PlaceButtonProps) {
  return (
    <button type="button" onClick={onClick} className={`grid min-h-12 gap-0.5 rounded-xl px-4 py-2 text-left ${primary ? 'bg-accent text-on-primary' : other}`}>
      <span className={`text-xs ${primary ? '' : 'text-on-surface-variant'}`}>{label}</span>
      <span className="font-semibold">{place}</span>
    </button>
  );
}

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
        <PlaceButton
          primary
          label={showStopped ? <Trans>Where you last touched the app</Trans> : <Trans>Continue where you left off</Trans>}
          place={describePlace(manifest, interaction)}
          onClick={() => onResume(interaction)}
        />
      ) : null}
      {showStopped ? (
        <PlaceButton label={<Trans>Where the audio stopped</Trans>} place={describePlace(manifest, stopped)} onClick={() => onResume(stopped)} />
      ) : null}
      <button type="button" onClick={onDismiss} className="min-h-12 text-sm text-on-surface-variant">
        <Trans>Start from here instead</Trans>
      </button>
    </section>
  );
}

interface ConflictProps {
  manifest: PublishedManifest;
  current: Progress;
  onJump: (place: Place) => void;
  onKeep: () => void;
}

/**
 * Another device has moved on. Nothing is saved until the Listener chooses. Both of its places are offered when
 * they are far apart (spec 034, A5).
 */
export function ConflictDialog({ manifest, current, onJump, onKeep }: ConflictProps) {
  const counts = countingPlace(manifest, current);
  const two = counts?.ask && current.interaction && current.stopped ? { interaction: current.interaction, stopped: current.stopped } : null;
  const there = counts?.place ?? current.stopped ?? current.interaction;
  const device = current.device;
  return (
    <div role="alertdialog" aria-labelledby="conflict-title" className="mx-auto grid w-full max-w-md gap-3 rounded-2xl bg-surface-high p-4 shadow-lg">
      <h3 id="conflict-title" className="font-semibold">
        <Trans>You listened further on another device</Trans>
      </h3>
      <p className="text-sm text-on-surface-variant">
        {two ? (
          <Trans>{device} has two places.</Trans>
        ) : there ? (
          <Trans>
            {current.device} is at {describePlace(manifest, there)}.
          </Trans>
        ) : null}
      </p>
      {two ? (
        <div className="grid gap-2">
          <PlaceButton
            primary
            label={<Trans>Where you last touched the app</Trans>}
            place={describePlace(manifest, two.interaction)}
            onClick={() => onJump(two.interaction)}
          />
          <PlaceButton
            other="bg-surface-low"
            label={<Trans>Where the audio stopped</Trans>}
            place={describePlace(manifest, two.stopped)}
            onClick={() => onJump(two.stopped)}
          />
        </div>
      ) : null}
      <div className="flex flex-wrap gap-2">
        {two || !there ? null : (
          <button type="button" onClick={() => onJump(there)} className="min-h-12 flex-1 rounded-full bg-accent px-4 font-semibold text-on-primary">
            <Trans>Jump there</Trans>
          </button>
        )}
        <button type="button" onClick={onKeep} className="min-h-12 flex-1 rounded-full bg-surface-low px-4">
          <Trans>Keep my place</Trans>
        </button>
      </div>
    </div>
  );
}
