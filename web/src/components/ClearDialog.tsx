import { Plural, Trans } from '@lingui/react/macro';
import type { NarrationStorage } from '../api/narration';
import { formatBytes } from '../lib/formatBytes';
import { ConfirmDialog } from './ConfirmDialog';

/** What the author asked to clear: all audio, the chunk cache, or one Chapter's audio. */
export type ClearRequest = { kind: 'audio' } | { kind: 'cache' } | { kind: 'chapter'; chapterId: string };

interface Props {
  request: ClearRequest;
  storage: NarrationStorage;
  onConfirm: () => void;
  onCancel: () => void;
}

/** Asks before narration files are deleted, and names what goes and how large it is. */
export function ClearDialog({ request, storage, onConfirm, onCancel }: Props) {
  const cache = formatBytes(storage.cacheBytes);
  if (request.kind === 'cache') {
    return (
      <ConfirmDialog title={<Trans>Clear chunk cache?</Trans>} confirmLabel={<Trans>Clear chunk cache</Trans>} onConfirm={onConfirm} onCancel={onCancel}>
        <Trans>Delete the chunk cache (about {cache})? Narrated audio stays. Narrating again takes longer.</Trans>
      </ConfirmDialog>
    );
  }
  const files = request.kind === 'chapter' ? storage.chapters[request.chapterId] : undefined;
  const size = formatBytes((files?.audioBytes ?? 0) + (files?.cacheBytes ?? 0));
  return (
    <ConfirmDialog title={<Trans>Clear audio?</Trans>} confirmLabel={<Trans>Clear audio</Trans>} onConfirm={onConfirm} onCancel={onCancel}>
      {request.kind === 'chapter' ? (
        <Trans>Delete this chapter&apos;s audio and its chunk cache (about {size})? This cannot be undone and narrating again takes time. Passages shared with other chapters are made again when needed.</Trans>
      ) : (
        <Plural
          value={storage.audioChapters}
          one={`Delete audio for # chapter and the chunk cache (about ${cache})? This cannot be undone and narrating again takes time.`}
          other={`Delete audio for # chapters and the chunk cache (about ${cache})? This cannot be undone and narrating again takes time.`}
        />
      )}
    </ConfirmDialog>
  );
}
