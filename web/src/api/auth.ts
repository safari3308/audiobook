export interface Me {
  sub: string;
  email?: string;
  name?: string;
  role: 'admin' | 'basic';
}

/** What /api/me says about this device. `offline` means the server could not be asked. */
export type MeState =
  | { status: 'signed-in'; me: Me }
  | { status: 'signed-out' }
  | { status: 'unavailable' }
  | { status: 'offline' };

export async function fetchMe(signal?: AbortSignal): Promise<MeState> {
  let res: Response;
  try {
    res = await fetch('/api/me', { signal });
  } catch {
    return { status: 'offline' };
  }
  if (res.ok) {
    try {
      return { status: 'signed-in', me: (await res.json()) as Me };
    } catch {
      // Not our JSON (a proxy page): the server cannot be asked.
      return { status: 'offline' };
    }
  }
  if (res.status === 401) {
    const body = (await res.json().catch(() => ({}))) as { code?: string };
    return body.code === 'signin_unavailable' ? { status: 'unavailable' } : { status: 'signed-out' };
  }
  // Any other answer (a server that predates sign-in, a proxy error) must not lock the reader out.
  return { status: 'offline' };
}

/** Throws unless the server says it is done: the session cookie is only cleared by its answer. */
export async function signOut(): Promise<void> {
  const res = await fetch('/auth/logout', { method: 'POST' });
  if (res.status !== 204) throw new Error(`Sign out failed with status ${res.status}`);
}

export const loginUrl = '/auth/login';
