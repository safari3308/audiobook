import { Trans } from '@lingui/react/macro';
import type { ChapterRef } from '../api/library';

/** Marks a Chapter without audio. */
export function NoAudioLabel({ noAudio }: { noAudio: ChapterRef['noAudio'] }) {
  return noAudio === 'later' ? <Trans>Audio later</Trans> : <Trans>Text only</Trans>;
}
