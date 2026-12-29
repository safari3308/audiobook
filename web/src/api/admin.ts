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
  code: { id: string; state: CodeState; secondsLeft: number };
  /** A shared publish token is accepted too. */
  sharedToken: boolean;
}

export interface NewCode {
  code: string;
  id: string;
  secondsLeft: number;
}

/** One Storage of the Library, as the Admin page shows it. */
export interface AdminStorage {
  name: string;
  label: string;
  main: boolean;
  reachable: boolean;
  /** False for a Storage that a Book or a removed file names and Hosting does not have. */
  configured: boolean;
  /** False where the used space is not counted, as on the filesystem. */
  counted: boolean;
  usedBytes: number | null;
  /** 0 is no limit. */
  limitBytes: number;
  /** Files of unpublished Books that are still to be deleted. */
  freeingBytes: number;
}

export interface AdminBook {
  id: string;
  title: string;
  publishedAt: string;
  audioBytes: number;
  /** The name people see of the Audio Storage. */
  audioStorage: string;
  /** False when Hosting does not have that Storage. */
  configured: boolean;
  /** What an unpublish frees, by Storage. */
  frees: { storage: string; bytes: number }[];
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
  storages: async () => ((await (await send('/api/admin/storages')).json()) as { storages: AdminStorage[] }).storages,
  /** Bytes still to be freed, by Storage name. It costs no storage request, so it can be polled. */
  freeing: async () => ((await (await send('/api/admin/storages/freeing')).json()) as { freeing: Record<string, number> }).freeing,
  books: async () => ((await (await send('/api/admin/books')).json()) as { books: AdminBook[] }).books,
  unpublish: async (id: string) => {
    await send(`/api/admin/books/${encodeURIComponent(id)}`, 'DELETE');
  },
};
