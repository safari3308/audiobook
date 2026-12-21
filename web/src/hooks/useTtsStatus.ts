import { narrationApi, type TtsStatus } from '../api/narration';
import { useAsync, type AsyncState } from './useAsync';

/**
 * The TTS service status for a language (voices, reachability, ffmpeg). Shared by the Narration controls and
 * the status bar so there is one request. `null` waits (the Book is not loaded yet).
 */
export function useTtsStatus(language: string | null): AsyncState<TtsStatus> & { reload: () => void } {
  const state = useAsync(() => (language === null ? new Promise<TtsStatus>(() => {}) : narrationApi.ttsStatus(language)), `tts:${language ?? ''}`);
  return language === null ? { status: 'loading', reload: state.reload } : state;
}
