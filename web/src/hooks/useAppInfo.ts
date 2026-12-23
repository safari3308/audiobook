import { useEffect, useState } from 'react';
import { fetchInfo, SignInRequired, type AppInfo } from '../api/info';
import { watchSession } from '../lib/session';

const MODE_KEY = 'audiobook.mode';

/** Storage can be unavailable (privacy mode); remembering the mode is a convenience and must never break the app. */
function rememberMode(mode: string) {
  try {
    localStorage.setItem(MODE_KEY, mode);
  } catch {
    // ignored
  }
}
function rememberedMode(): string | null {
  try {
    return localStorage.getItem(MODE_KEY);
  } catch {
    return null;
  }
}

export type AppInfoState =
  | { status: 'loading' }
  | { status: 'ready'; info: AppInfo }
  /** A Studio with sign-in, and no session. */
  | { status: 'signed-out' }
  | { status: 'error'; message: string };

/** Loads /api/info once and reports it; the backend decides whether this is Studio or Hosting. */
export function useAppInfo(): AppInfoState {
  const [state, setState] = useState<AppInfoState>({ status: 'loading' });

  useEffect(() => {
    const controller = new AbortController();
    fetchInfo(controller.signal)
      .then((info) => {
        rememberMode(info.mode);
        // Before any page asks for anything.
        if (info.mode === 'studio' && info.signIn) watchSession();
        setState({ status: 'ready', info });
      })
      .catch((err: unknown) => {
        if (controller.signal.aborted) return;
        if (err instanceof SignInRequired) {
          setState({ status: 'signed-out' });
          return;
        }
        // Offline, a device that has used Hosting before opens it again so downloads stay reachable.
        if (rememberedMode() === 'hosting') {
          setState({ status: 'ready', info: { name: 'audiobook', version: '', mode: 'hosting' } });
          return;
        }
        setState({ status: 'error', message: err instanceof Error ? err.message : String(err) });
      });
    return () => controller.abort();
  }, []);

  return state;
}
