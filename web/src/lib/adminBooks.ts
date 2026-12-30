import type { AdminBook, AdminStorage } from '../api/admin';

export const STORAGE_FILTER_ALL = '__all__';
export const STORAGE_FILTER_UNCONFIGURED = '__unconfigured__';

export type AdminBookSortKey = 'title' | 'audioBytes' | 'publishedAt';

export interface StorageFilterOption {
  value: string;
  label: string;
}

/** Builds unique Audio Storage filter options from configured Storages. */
export function buildStorageFilterOptions(storages: AdminStorage[]): StorageFilterOption[] {
  const seen = new Set<string>();
  const out: StorageFilterOption[] = [];
  for (const s of storages) {
    if (!s.configured || seen.has(s.label)) continue;
    seen.add(s.label);
    out.push({ value: s.label, label: s.label });
  }
  return out;
}

/** Checks whether a Book matches the selected Audio Storage filter value. */
export function matchesStorageFilter(book: AdminBook, filterValue: string): boolean {
  if (!filterValue || filterValue === STORAGE_FILTER_ALL) return true;
  if (filterValue === STORAGE_FILTER_UNCONFIGURED) return !book.configured;
  return book.configured && book.audioStorage === filterValue;
}

/** Formats a Storage kind id for display badges. */
export function formatStorageKind(kind: string): string {
  if (kind.toLowerCase() === 's3') return 'S3';
  if (kind.toLowerCase() === 'folder') return 'Folder';
  return kind;
}

/** Returns destination Storages that can receive Audio Moves. */
export function movableStorages(storages: AdminStorage[]): AdminStorage[] {
  return storages.filter((s) => s.configured && s.takesAudio !== false);
}

/** Picks the default destination Storage, preferring a non-main Storage when available. */
export function defaultMoveDestination(places: AdminStorage[], picked: string): AdminStorage | undefined {
  return places.find((s) => s.name === picked) ?? places.find((s) => !s.main) ?? places[0];
}

/** Resolves a Storage label from its internal name, supporting legacy `"main"` move records. */
export function storageLabelOf(storages: AdminStorage[], name: string): string {
  return (
    storages.find((s) => s.name === name)?.label ??
    (name === 'main' ? storages.find((s) => s.main)?.label : undefined) ??
    name
  );
}
