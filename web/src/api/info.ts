export type AppMode = 'studio' | 'hosting';

export interface AppInfo {
  name: string;
  version: string;
  mode: AppMode;
  /** Studio asks for sign-in (spec 029). */
  signIn?: boolean;
}

/** Studio has sign-in and nobody is signed in: it answers nothing else then. */
export class SignInRequired extends Error {}

export async function fetchInfo(signal?: AbortSignal): Promise<AppInfo> {
  const res = await fetch('/api/info', { signal });
  if (res.status === 401) {
    const body = (await res.json().catch(() => ({}))) as { code?: string };
    if (body.code === 'signin_required') throw new SignInRequired('sign in required');
  }
  if (!res.ok) {
    throw new Error(`GET /api/info failed with status ${res.status}`);
  }
  const body = (await res.json()) as Partial<AppInfo>;
  if (body.mode !== 'studio' && body.mode !== 'hosting') {
    throw new Error('GET /api/info returned an unknown mode');
  }
  return { name: body.name ?? 'audiobook', version: body.version ?? '', mode: body.mode, ...(body.signIn ? { signIn: true } : {}) };
}
