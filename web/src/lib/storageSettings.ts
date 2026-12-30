import type { AdminStorage, StorageInput, StorageKind } from '../api/admin';

const GB_BYTES = 1_000_000_000;

export type LibraryNotReadyCode = 'library_starting' | 'library_none' | 'library_locked' | 'library_unreachable';

export function isLibraryNotReadyCode(code?: string): code is LibraryNotReadyCode {
  return code === 'library_starting' || code === 'library_none' || code === 'library_locked' || code === 'library_unreachable';
}

export interface StorageDraft {
  name: string;
  label: string;
  kind: string;
  fields: Record<string, string>;
  secrets: Record<string, string>;
  limitGb: string;
  takesAudio: boolean;
}

export function createAddDraft(kinds: StorageKind[], isFirst: boolean, hasMasterKey: boolean): StorageDraft {
  const preferred = !hasMasterKey ? kinds.find((k) => !k.fields.some((f) => f.secret)) : undefined;
  const kind = preferred ?? kinds.find((k) => k.id === 'folder') ?? kinds[0];
  return {
    name: isFirst ? 'main' : '',
    label: '',
    kind: kind?.id ?? 'folder',
    fields: {},
    secrets: {},
    limitGb: '',
    takesAudio: true,
  };
}

export function createEditDraft(storage: AdminStorage): StorageDraft {
  return {
    name: storage.name,
    label: storage.label,
    kind: storage.kind ?? '',
    fields: { ...(storage.fields ?? {}) },
    secrets: {},
    limitGb: formatLimitGb(storage.limitBytes),
    takesAudio: storage.takesAudio ?? true,
  };
}

/** Formats decimal GB bytes for the limit input (0 renders as empty string). */
export function formatLimitGb(bytes: number): string {
  if (!bytes || bytes <= 0) return '';
  const gb = bytes / GB_BYTES;
  return Number.isInteger(gb) ? String(gb) : String(Number(gb.toFixed(3)));
}

/** Parses a decimal GB input into bytes; returns null when negative or not a finite number. */
export function parseLimitGb(raw: string): number | null {
  const trimmed = raw.trim();
  if (trimmed === '') return 0;
  const n = Number(trimmed);
  if (!Number.isFinite(n) || n < 0) return null;
  return Math.round(n * GB_BYTES);
}

/** Builds a StorageInput payload containing only fields declared by kind, omitting empty secrets. */
export function buildStorageInput(draft: StorageDraft, kind: StorageKind): StorageInput | null {
  const limitBytes = parseLimitGb(draft.limitGb);
  if (limitBytes === null) return null;
  const fields: Record<string, string> = {};
  const secrets: Record<string, string> = {};
  for (const f of kind.fields) {
    if (f.secret) {
      const v = draft.secrets[f.name] ?? '';
      if (v !== '') secrets[f.name] = v;
    } else {
      fields[f.name] = (draft.fields[f.name] ?? '').trim();
    }
  }
  const input: StorageInput = {
    name: draft.name.trim(),
    label: draft.label.trim(),
    kind: kind.id,
    fields,
    limitBytes,
    takesAudio: draft.takesAudio,
  };
  if (Object.keys(secrets).length > 0) input.secrets = secrets;
  return input;
}

/** Reports whether editing draft changed any field marked clearsSecrets (requiring re-entry of secrets). */
export function hasClearsSecretsChange(draft: StorageDraft, kind: StorageKind, original: AdminStorage | null): boolean {
  if (!original) return false;
  return kind.fields.some((f) => {
    if (f.secret || !f.clearsSecrets) return false;
    return (draft.fields[f.name] ?? '').trim() !== (original.fields?.[f.name] ?? '').trim();
  });
}

/** Reports whether a Storage kind declares any secret field. */
export function kindHasSecrets(kind: StorageKind | undefined): boolean {
  return Boolean(kind?.fields.some((f) => f.secret));
}
