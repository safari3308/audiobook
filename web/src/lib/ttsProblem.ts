import type { TtsStatus } from '../api/narration';
import type { AsyncState } from '../hooks/useAsync';

/** Why narration cannot start because of the TTS service, the added voices or ffmpeg; '' when it can. */
export type TtsProblem = '' | 'checking' | 'error' | 'voices' | 'unreachable' | 'refused' | 'no-ffmpeg';

export function ttsProblem(tts: AsyncState<TtsStatus>): TtsProblem {
  if (tts.status === 'loading') return 'checking';
  if (tts.status === 'error') return 'error';
  // First: it stays wrong whatever the service does.
  if (tts.data.voicesError) return 'voices';
  if (!tts.data.reachable) return 'unreachable';
  if (tts.data.refused) return 'refused';
  return tts.data.ffmpeg ? '' : 'no-ffmpeg';
}

export type TtsReach = 'checking' | 'reachable' | 'unreachable';

export function ttsReach(tts: AsyncState<TtsStatus>): TtsReach {
  if (tts.status === 'loading') return 'checking';
  return tts.status === 'ready' && tts.data.reachable ? 'reachable' : 'unreachable';
}
