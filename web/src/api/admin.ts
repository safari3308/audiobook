import { ApiError } from './books';

export interface ConnectedStudio {
  id: string;
  name: string;
  createdAt: string;
  createdBy: string;
  lastUsedAt: string;
  expiresAt: string;
  expired: boolean;
}

export type CodeState = 'none' | 'active' | 'used' | 'expired' | 'cancelled';

export interface AdminStudios {
  studios: ConnectedStudio[];
  /** The newest Pairing Code, without the code itself. */
  code: { id: number; state: CodeState; secondsLeft: number };
  /** A shared publish token is accepted too. */
  sharedToken: boolean;
}

export interface NewCode {
  code: string;
  id: number;
  secondsLeft: number;
}

async function send(url: string, method = 'GET'): Promise<Response> {
  const res = await fetch(url, { method });
  if (!res.ok) throw new ApiError(res.status, `Request failed with status ${res.status}`);
  return res;
}

export const adminApi = {
  studios: async () => (await send('/api/admin/studios')).json() as Promise<AdminStudios>,
  createCode: async () => (await send('/api/admin/pairing-code', 'POST')).json() as Promise<NewCode>,
  revoke: async (id: string) => {
    await send(`/api/admin/studios/${encodeURIComponent(id)}`, 'DELETE');
  },
};
