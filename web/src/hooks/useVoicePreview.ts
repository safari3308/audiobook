import { useCallback, useEffect, useRef, useState } from 'react';
import { narrationApi } from '../api/narration';

/** Plays a short sample of a voice. Leaving the component stops it and frees the sound. */
export function useVoicePreview() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const player = useRef<HTMLAudioElement | null>(null);
  const objectUrl = useRef<string | null>(null);
  const gone = useRef(false);

  const release = useCallback(() => {
    player.current?.pause();
    if (objectUrl.current) URL.revokeObjectURL(objectUrl.current);
    objectUrl.current = null;
  }, []);
  useEffect(() => {
    gone.current = false;
    return () => {
      gone.current = true;
      release();
    };
  }, [release]);

  const play = useCallback(
    async (voice: string, language: string, speed: number) => {
      setBusy(true);
      setError('');
      try {
        const blob = await narrationApi.preview(voice, language, speed);
        if (gone.current) return; // closed while the sample was being made
        release();
        objectUrl.current = URL.createObjectURL(blob);
        const audio = new Audio(objectUrl.current);
        player.current = audio;
        audio.addEventListener('ended', release);
        await audio.play();
      } catch (err) {
        release();
        if (!gone.current) setError(err instanceof Error ? err.message : String(err));
      } finally {
        if (!gone.current) setBusy(false);
      }
    },
    [release]
  );

  return { busy, error, play };
}
