import { useEffect } from 'react';
import { narrationApi, type TtsStatus } from '../api/narration';
import { useAsync, type AsyncState } from './useAsync';

/** How often a visible page asks again; the service may be started or die while the Book is open. */
export const TTS_RECHECK_MS = 30000;

/**
 * The TTS service status for a language (voices, reachability, ffmpeg). Shared by the Narration controls and
 * the status bar so there is one request. `null` waits (the Book is not loaded yet). It asks again when the
 * window regains focus and every 30 s while the page is visible.
 */
export function useTtsStatus(language: string | null): AsyncState<TtsStatus> & { reload: () => void } {
  const state = useAsync(() => (language === null ? new Promise<TtsStatus>(() => {}) : narrationApi.ttsStatus(language)), `tts:${language ?? ''}`);
  const { reload } = state;
  useEffect(() => {
    if (language === null) return;
    const again = () => {
      if (document.visibilityState !== 'hidden') reload();
    };
    const timer = setInterval(again, TTS_RECHECK_MS);
    window.addEventListener('focus', again);
    document.addEventListener('visibilitychange', again);
    return () => {
      clearInterval(timer);
      window.removeEventListener('focus', again);
      document.removeEventListener('visibilitychange', again);
    };
  }, [language, reload]);
  return language === null ? { status: 'loading', reload } : state;
}
