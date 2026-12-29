import type { PublishPlaces, StorageState } from '../api/publish';

/** Why a Storage cannot take the audio of a Book. */
export type StorageRefusal = 'unreachable' | 'too-large';

/** The author chooses only at the first publish of a Book, and only when there are several Storages. */
export const offersChoice = (places: PublishPlaces | null): boolean => places !== null && !places.published && places.storages.length > 1;

/** What a publish with its audio in `storage` puts there; the other files always go to the Main Storage. */
export const neededBytes = (places: PublishPlaces, storage: StorageState): number => places.audioBytes + (storage.main ? places.otherBytes : 0);

/** Null when there is no limit, or when the used space is not known: Hosting then checks at the publish. */
export const freeBytes = (storage: StorageState): number | null =>
  storage.limitBytes > 0 && storage.usedBytes !== null ? Math.max(0, storage.limitBytes - storage.usedBytes) : null;

/** A Storage is refused only for what no upload can change: the audio is larger than all it may hold. */
export function refusal(places: PublishPlaces, storage: StorageState): StorageRefusal | null {
  if (!storage.reachable) return 'unreachable';
  return storage.limitBytes > 0 && places.audioBytes > storage.limitBytes ? 'too-large' : null;
}

/**
 * The Book seems not to fit what is free. Only a warning: after a cancelled upload, what arrived and what the old
 * plan reserved count as used, and Hosting alone knows what is still missing.
 */
export function mayNotFit(places: PublishPlaces, storage: StorageState): boolean {
  const free = freeBytes(storage);
  return refusal(places, storage) === null && free !== null && neededBytes(places, storage) > free;
}

/** The author's pick while Hosting still lists it, else the Main Storage. */
export const selectedStorage = (places: PublishPlaces, picked: string): StorageState | undefined =>
  places.storages.find((s) => s.name === picked) ?? places.storages.find((s) => s.main);
