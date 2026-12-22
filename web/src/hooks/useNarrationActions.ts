import { useCallback, useState } from 'react';
import { narrationApi } from '../api/narration';

interface Options {
  bookId: string;
  /** Called after every attempt, so the page reloads the narration state. */
  onChanged: () => void;
  /** Gets the message of a failure, and '' when a new attempt starts. */
  onError: (message: string) => void;
}

const messageOf = (err: unknown) => (err instanceof Error ? err.message : String(err));

/** Starting, pausing and resuming a Book's narration, and saving its voice. One request at a time. */
export function useNarrationActions({ bookId, onChanged, onError }: Options) {
  const [busy, setBusy] = useState<'' | 'start' | 'pause'>('');

  const run = useCallback(
    async (kind: 'start' | 'pause', action: () => Promise<unknown>) => {
      setBusy(kind);
      onError('');
      let ok = true;
      try {
        await action();
      } catch (err) {
        ok = false;
        onError(messageOf(err));
      }
      onChanged();
      setBusy('');
      return ok;
    },
    [onChanged, onError]
  );

  /** Narrates the named Chapters. With `replace` their audio is made again from scratch. */
  const start = useCallback((ids: string[], replace = false) => run('start', () => narrationApi.start(bookId, ids, replace)), [run, bookId]);
  const pause = useCallback(() => run('pause', () => narrationApi.cancel(bookId)), [run, bookId]);

  /** Saves the voice; resolves with '' or with why it was refused, for the popover to show. */
  const saveVoice = useCallback(
    async (voice: string, speed: number, voiceName = '') => {
      try {
        await narrationApi.setVoice(bookId, voice, speed, voiceName);
      } catch (err) {
        return messageOf(err);
      } finally {
        onChanged();
      }
      return '';
    },
    [bookId, onChanged]
  );

  return { busy, start, pause, saveVoice };
}
