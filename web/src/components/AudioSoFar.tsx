import { Trans, useLingui } from '@lingui/react/macro';
import type { ChapterRef } from '../api/library';
import { audioSummary } from '../lib/audioChapters';

/** How much audio a Book has while more is to come; nothing once it is all there. */
export function AudioSoFar({ chapters }: { chapters: ChapterRef[] }) {
  const { i18n } = useLingui();
  const summary = audioSummary(chapters);
  if (!summary.audioLater) return null;
  const withAudio = i18n.number(summary.withAudio);
  const planned = i18n.number(summary.planned);
  return (
    <p className="text-xs text-on-surface-variant">
      <Trans>
        Audio so far for {withAudio} of {planned} chapters
      </Trans>
    </p>
  );
}
