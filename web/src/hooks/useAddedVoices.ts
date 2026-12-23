import { useCallback, useState } from 'react';
import { useLingui } from '@lingui/react/macro';
import { ApiError } from '../api/books';
import { narrationApi, type AddedVoice, type TtsVoice } from '../api/narration';
import { voiceLabel } from '../lib/voices';

/** The form that is open: an added voice to edit, or null for a new one. */
export interface VoiceForm {
  voice: AddedVoice | null;
}

export interface VoiceRemoval {
  code: string;
  label: string;
  /** How many Books use it. */
  books: number;
}

const message = (err: unknown) => (err instanceof Error ? err.message : String(err));

const toAdded = (v: TtsVoice): AddedVoice => ({
  code: v.id,
  languages: v.languages,
  name: v.displayName ?? '',
  gender: v.gender === 'female' || v.gender === 'male' ? v.gender : '',
});

/** Adding, editing and removing the voices of an OpenAI-compatible service. `onChanged` loads the list again. */
export function useAddedVoices(onChanged?: () => void) {
  const { t } = useLingui();
  const [form, setForm] = useState<VoiceForm | null>(null);
  const [removing, setRemoving] = useState<VoiceRemoval | null>(null);
  const [error, setError] = useState('');

  /** The two ordinary refusals are said in the reader's language; others as the server words them. */
  const explain = (err: unknown) => {
    if (err instanceof ApiError && err.status === 409) return t`There is already a voice with this code.`;
    if (err instanceof ApiError && err.status === 404) return t`This voice is no longer there. Reload the page.`;
    return message(err);
  };

  const add = useCallback(() => {
    setError('');
    setForm({ voice: null });
  }, []);
  const edit = useCallback((v: TtsVoice) => {
    setError('');
    setForm({ voice: toAdded(v) });
  }, []);
  const close = useCallback(() => setForm(null), []);

  /** Resolves with '' or with why the voice was not saved. */
  const save = async (voice: AddedVoice) => {
    try {
      await (form?.voice ? narrationApi.updateVoice(voice) : narrationApi.addVoice(voice));
    } catch (err) {
      return explain(err);
    }
    onChanged?.();
    return '';
  };

  const askRemove = async (v: TtsVoice) => {
    setError('');
    try {
      const { books } = await narrationApi.voiceUsage(v.id);
      setRemoving({ code: v.id, label: voiceLabel(v), books });
    } catch (err) {
      setError(message(err));
    }
  };
  const cancelRemove = useCallback(() => setRemoving(null), []);
  const remove = async () => {
    if (!removing) return;
    setRemoving(null);
    try {
      await narrationApi.removeVoice(removing.code);
      onChanged?.();
    } catch (err) {
      setError(explain(err));
    }
  };

  return { form, removing, error, add, edit, close, save, askRemove, cancelRemove, remove };
}
