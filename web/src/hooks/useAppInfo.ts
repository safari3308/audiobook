import { useEffect, useState } from 'react';
import { fetchInfo, type AppInfo } from '../api/info';

const MODE_KEY = 'audiobook.mode';

export type AppInfoState =
  | { status: 'loading' }
  | { status: 'ready'; info: AppInfo }
  | { status: 'error'; message: string };

/** Loads /api/info once and reports it; the backend decides whether this is Studio or Hosting. */
export function useAppInfo(): AppInfoState {
  const [state, setState] = useState<AppInfoState>({ status: 'loading' });

  useEffect(() => {
    const controller = new AbortController();
    fetchInfo(controller.signal)
      .then((info) => {
        localStorage.setItem(MODE_KEY, info.mode);
        setState({ status: 'ready', info });
      })
      .catch((err: unknown) => {
        if (controller.signal.aborted) return;
        // Offline, a device that has used Hosting before opens it again so downloads stay reachable.
        if (localStorage.getItem(MODE_KEY) === 'hosting') {
          setState({ status: 'ready', info: { name: 'audiobook', version: '', mode: 'hosting' } });
          return;
        }
        setState({ status: 'error', message: err instanceof Error ? err.message : String(err) });
      });
    return () => controller.abort();
  }, []);

  return state;
}
