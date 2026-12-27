import { memo } from 'react';
import { Link } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import type { PublishedManifest } from '../api/library';
import { hasAudio } from '../lib/audioChapters';
import type { DownloadIndex } from '../lib/offline';
import { formatClock } from '../lib/playback';
import { DownloadButton } from './DownloadButton';
import { NoAudioLabel } from './NoAudioLabel';

/** The id of the list entry the Listener is in. */
export const CURRENT_CHAPTER_ID = 'current-chapter';

interface Props {
  manifest: PublishedManifest;
  downloads: DownloadIndex;
  /** The Chapter the Listener is in, or null. */
  currentId: string | null;
}

/** The Chapters of a published Book. It may hold thousands, so it is redrawn only when one of the props changes. */
export const ListenChapters = memo(function ListenChapters({ manifest, downloads, currentId }: Props) {
  return (
    <ol className="grid gap-2">
      {manifest.chapters.map((c) => {
        const current = c.id === currentId;
        return (
          <li
            key={c.id}
            id={current ? CURRENT_CHAPTER_ID : undefined}
            className={`flex items-center justify-between gap-3 rounded-xl p-3 [contain-intrinsic-size:auto_4.25rem] [content-visibility:auto] ${current ? 'border-l-4 border-primary bg-surface-high' : 'bg-surface-low'}`}
          >
            <Link to={`/books/${manifest.id}/chapters/${c.id}`} aria-current={current ? 'true' : undefined} className="grid min-h-11 flex-1 content-center">
              {current ? (
                <span className="text-xs font-semibold text-primary">
                  <Trans>You are here</Trans>
                </span>
              ) : null}
              <span className="font-medium leading-tight">{c.title}</span>
              <span className="text-xs text-on-surface-variant">{hasAudio(c) ? formatClock(c.durationSeconds) : <NoAudioLabel noAudio={c.noAudio} />}</span>
            </Link>
            <DownloadButton
              manifest={manifest}
              chapterId={c.id}
              initiallyDownloaded={Boolean(downloads[manifest.id]?.chapters[c.id])}
              audioAvailable={hasAudio(c) && Boolean(downloads[manifest.id]?.chapters[c.id]?.textOnly)}
            />
          </li>
        );
      })}
    </ol>
  );
});
