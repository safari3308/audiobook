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
  kind?: string;
  main: boolean;
  state?: string;
  reason?: string;
  reachable: boolean;
  /** False for a Storage that a Book or a removed file names and Hosting does not have. */
  configured: boolean;
  /** False where the used space is not counted, as on the filesystem. */
  counted: boolean;
  usedBytes: number | null;
  /** Available disk space when the driver reports it (for example, a folder Storage). */
  freeBytes?: number | null;
  /** 0 is no limit. */
  limitBytes: number;
  /** Files of unpublished Books that are still to be deleted. */
  freeingBytes: number;
  /** Old audio of moved Books, and when the last of it is due to be deleted. */
  retiringBytes: number;
  retiringUntil?: string;
  takesAudio?: boolean;
  fields?: Record<string, string>;
  hasSecrets?: Record<string, boolean>;
}

export interface StorageSettingsStatus {
  state: 'starting' | 'none' | 'locked' | 'unreachable' | 'ready';
  reason?: string;
  readOnly: boolean;
  readOnlyReason?: string;
  hasMasterKey: boolean;
  removableEnvVars?: string[];
}

export interface AdminStoragesResponse {
  storages: AdminStorage[];
  status?: StorageSettingsStatus;
}

export interface StorageKindField {
  name: string;
  label: string;
  required: boolean;
  secret: boolean;
  clearsSecrets?: boolean;
  changesLocation?: boolean;
}

export interface StorageKind {
  id: string;
  fields: StorageKindField[];
}

export interface ExistingLibrary {
  id?: string;
  bookCount: number;
}

export interface StorageCheckResult {
  ok: boolean;
  existingLibrary?: ExistingLibrary;
}

export interface StorageInput {
  name: string;
  label: string;
  kind: string;
  fields: Record<string, string>;
  secrets?: Record<string, string>;
  limitBytes: number;
  takesAudio: boolean;
}

export type MoveState = 'queued' | 'copying' | 'stopped' | 'done' | 'cancelled';

/** Why Hosting did not take something, or why a move waits. `code` names the reasons the page translates. */
export interface Refusal {
  error: string;
  code?: string;
  /** The label of the Storage the reason is about. */
  storage?: string;
}

/** One move of the audio of a Book to another Storage. */
export interface AudioMove {
  id: number;
  book: string;
  title: string;
  /** Names of Storages, not their labels. */
  from: string;
  to: string;
  state: MoveState;
  filesDone: number;
  filesTotal: number;
  bytesDone: number;
  bytesTotal: number;
  error?: string;
  errorCode?: string;
  errorStorage?: string;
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

/** A refusal of an Admin route. */
export class AdminError extends ApiError {
  storage?: string;
  step?: string;
  reasons?: string[];
  existingLibrary?: ExistingLibrary;
  /** What Hosting says, in English; empty when it said nothing. */
  reason = '';
}

async function send(url: string, method = 'GET', body?: unknown): Promise<Response> {
  const res = await fetch(url, body === undefined ? { method } : { method, body: JSON.stringify(body), headers: { 'Content-Type': 'application/json' } });
  if (!res.ok) {
    const error = new AdminError(res.status, `Request failed with status ${res.status}`);
    try {
      const said = (await res.json()) as Partial<Refusal> & {
        step?: string;
        reasons?: string[];
        existingLibrary?: ExistingLibrary;
      };
      error.code = said.code;
      error.storage = said.storage;
      error.step = said.step;
      error.reasons = said.reasons;
      error.existingLibrary = said.existingLibrary;
      error.reason = said.error ?? '';
    } catch {
      // No body, or not Hosting's own.
    }
    throw error;
  }
  return res;
}

export const adminApi = {
  studios: async () => (await send('/api/admin/studios')).json() as Promise<AdminStudios>,
  createCode: async () => (await send('/api/admin/pairing-code', 'POST')).json() as Promise<NewCode>,
  revoke: async (id: string) => {
    await send(`/api/admin/studios/${encodeURIComponent(id)}`, 'DELETE');
  },
  storagesWithStatus: async () => (await send('/api/admin/storages')).json() as Promise<AdminStoragesResponse>,
  storages: async () => ((await (await send('/api/admin/storages')).json()) as { storages: AdminStorage[] }).storages,
  storageKinds: async () => ((await (await send('/api/admin/storage-kinds')).json()) as { kinds: StorageKind[] }).kinds,
  checkStorage: async (input: StorageInput, existingName?: string) =>
    (await send('/api/admin/storages/check', 'POST', existingName ? { ...input, existingName } : input)).json() as Promise<StorageCheckResult>,
  addStorage: async (input: StorageInput, takeOver = false) =>
    (await send('/api/admin/storages', 'POST', takeOver ? { ...input, takeOver: true } : input)).json() as Promise<AdminStorage>,
  updateStorage: async (name: string, input: StorageInput) =>
    (await send(`/api/admin/storages/${encodeURIComponent(name)}`, 'PUT', input)).json() as Promise<AdminStorage>,
  removeStorage: async (name: string) => {
    await send(`/api/admin/storages/${encodeURIComponent(name)}`, 'DELETE');
  },
  /** Bytes still to be freed, by Storage name. It costs no storage request, so it can be polled. */
  freeing: async () => ((await (await send('/api/admin/storages/freeing')).json()) as { freeing: Record<string, number> }).freeing,
  books: async () => ((await (await send('/api/admin/books')).json()) as { books: AdminBook[] }).books,
  unpublish: async (id: string) => {
    await send(`/api/admin/books/${encodeURIComponent(id)}`, 'DELETE');
  },
  /** It costs no storage request, so it can be polled. */
  moves: async () => ((await (await send('/api/admin/audio-moves')).json()) as { moves: AudioMove[] }).moves,
  /** Each Book is taken or refused on its own, in the order given. */
  move: async (books: string[], to: string) =>
    ((await (await send('/api/admin/audio-moves', 'POST', { books, to })).json()) as { refused: (Refusal & { book: string })[] }).refused,
  continueMove: async (id: number) => {
    await send(`/api/admin/audio-moves/${id}/continue`, 'POST');
  },
  /** Answers once a running copy has stopped. */
  cancelMove: async (id: number) => {
    await send(`/api/admin/audio-moves/${id}`, 'DELETE');
  },
};
