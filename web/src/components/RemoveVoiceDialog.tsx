import { Plural, Trans } from '@lingui/react/macro';
import { ConfirmDialog } from './ConfirmDialog';

interface Props {
  label: string;
  /** How many Books use the voice. */
  books: number;
  onConfirm: () => void;
  onCancel: () => void;
}

/** Asks before an added voice is removed, and names how many Books use it. */
export function RemoveVoiceDialog({ label, books, onConfirm, onCancel }: Props) {
  return (
    <ConfirmDialog title={<Trans>Remove the voice “{label}”?</Trans>} confirmLabel={<Trans>Remove voice</Trans>} onConfirm={onConfirm} onCancel={onCancel}>
      {books > 0 ? (
        <Plural
          value={books}
          one="# book uses it. It keeps its audio and the voice code, and needs another voice before it is narrated again."
          other="# books use it. They keep their audio and the voice code, and need another voice before they are narrated again."
        />
      ) : (
        <Trans>No book uses it.</Trans>
      )}
    </ConfirmDialog>
  );
}
