import { Trans } from '@lingui/react/macro';
import type { TtsVoice } from '../api/narration';
import { TTS_DOCS_URL } from '../lib/docs';

interface Props {
  /** The voice chosen in the list, when it is one. */
  chosen: TtsVoice | undefined;
  /** No voice has been added yet. */
  empty: boolean;
  onAdd: () => void;
  onEdit: (voice: TtsVoice) => void;
  onRemove: (voice: TtsVoice) => void;
}

/** What can be done with the added voices, under the list: the options of a listbox cannot hold buttons. */
export function AddedVoiceActions({ chosen, empty, onAdd, onEdit, onRemove }: Props) {
  const button = 'min-h-9 rounded-lg bg-surface-high px-3 text-sm hover:bg-surface-highest aria-disabled:cursor-not-allowed aria-disabled:opacity-50';
  return (
    <div className="grid gap-2">
      {empty ? (
        <p className="text-xs text-on-surface-variant">
          <Trans>
            No voice has been added. A voice code is the name your TTS service gives a voice; you find it in its
            documentation.
          </Trans>{' '}
          <a href={TTS_DOCS_URL} target="_blank" rel="noreferrer" className="text-primary underline">
            <Trans>About voice codes</Trans>
          </a>
        </p>
      ) : null}
      <div className="flex gap-2">
        <button type="button" onClick={onAdd} className={`${button} flex-1`}>
          <Trans>Add a voice</Trans>
        </button>
        <button type="button" aria-disabled={!chosen} onClick={() => chosen && onEdit(chosen)} className={button}>
          <Trans>Edit</Trans>
        </button>
        <button type="button" aria-disabled={!chosen} onClick={() => chosen && onRemove(chosen)} className={button}>
          <Trans>Remove</Trans>
        </button>
      </div>
    </div>
  );
}
