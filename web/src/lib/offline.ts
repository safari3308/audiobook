import { OFFLINE_CACHE, fileUrl, manifestUrl, type ChapterRef, type PublishedManifest } from '../api/library';
import { hasAudio } from './audioChapters';

const INDEX_KEY = 'audiobook.downloads';

/**
 * Every published audio file is AAC in M4A (ADR-0003). WebKit plays a blob URL only when the Blob has an
 * audio type, and object Storage may answer with a generic one, or none.
 */
export const AUDIO_TYPE = 'audio/mp4';

export interface DownloadedChapter {
  title: string;
  bytes: number;
  at: string;
  /** No audio was stored: the Chapter had none then. Entries without it have audio. */
  textOnly?: true;
}

export interface DownloadedBook {
  title: string;
  author: string;
  cover?: string;
  chapters: Record<string, DownloadedChapter>;
}

export type DownloadIndex = Record<string, DownloadedBook>;

export function readIndex(): DownloadIndex {
  try {
    return JSON.parse(localStorage.getItem(INDEX_KEY) ?? '{}') as DownloadIndex;
  } catch {
    return {};
  }
}

function writeIndex(index: DownloadIndex) {
  localStorage.setItem(INDEX_KEY, JSON.stringify(index));
}

export function isDownloaded(bookId: string, chapterId: string): boolean {
  return Boolean(readIndex()[bookId]?.chapters[chapterId]);
}

export function totalBytes(index: DownloadIndex = readIndex()): number {
  return Object.values(index).reduce(
    (sum, b) => sum + Object.values(b.chapters).reduce((s, c) => s + c.bytes, 0),
    0
  );
}

/** The stored copy lacks audio that the Chapter has by now, or has audio that it has lost. */
export function isOutOfDate(bookId: string, chapter: Pick<ChapterRef, 'id' | 'parts'>): boolean {
  const entry = readIndex()[bookId]?.chapters[chapter.id];
  return entry !== undefined && Boolean(entry.textOnly) === hasAudio(chapter);
}

/** URLs a Chapter needs offline: its text, and every Part's audio and timing. */
export function chapterUrls(manifest: PublishedManifest, chapterId: string): string[] {
  const chapter = manifest.chapters.find((c) => c.id === chapterId);
  if (!chapter) return [];
  return [
    fileUrl(manifest.id, `chapters/${chapter.id}.json`),
    ...chapter.parts.flatMap((p) => [fileUrl(manifest.id, p.audio), fileUrl(manifest.id, p.timing)]),
  ];
}

export class DownloadError extends Error {}

/**
 * Stores a Chapter in the offline cache. Either every file is stored or none: on any failure what was
 * stored by this call is removed again and a DownloadError is thrown.
 */
export async function downloadChapter(
  manifest: PublishedManifest,
  chapterId: string,
  onProgress?: (done: number, total: number) => void,
  signal?: AbortSignal
): Promise<void> {
  const chapter = manifest.chapters.find((c) => c.id === chapterId);
  if (!chapter) throw new DownloadError('Chapter not found');
  const entry = readIndex()[manifest.id]?.chapters[chapterId];
  // Already stored: keep it, unless it is only the text and there is audio now. A failed second run must never
  // delete a good copy.
  if (entry && !(entry.textOnly && hasAudio(chapter))) return;
  const [text, ...audio] = chapterUrls(manifest, chapterId);
  // The text last: when the audio fails, the stored text stays the one that was read before.
  const urls = [...audio, text];
  const cache = await caches.open(OFFLINE_CACHE);
  const stored: string[] = [];
  let bytes = 0;
  try {
    for (const [i, url] of urls.entries()) {
      const res = await fetch(url, { signal });
      if (!res.ok) throw new DownloadError(`Could not download (${res.status})`);
      const blob = await res.blob();
      bytes += blob.size;
      const type = url.endsWith('.m4a') ? AUDIO_TYPE : (res.headers.get('Content-Type') ?? '');
      const had = entry !== undefined && (await cache.match(url)) !== undefined;
      await cache.put(url, new Response(blob, { headers: { 'Content-Type': type } }));
      if (!had) stored.push(url);
      onProgress?.(i + 1, urls.length);
    }
    // The manifest and cover let the Book open offline.
    const extras = [manifestUrl(manifest.id), ...(manifest.cover ? [fileUrl(manifest.id, manifest.cover)] : [])];
    for (const url of extras) {
      const res = await fetch(url, { signal });
      if (res.ok) await cache.put(url, res);
    }
  } catch (err) {
    await Promise.all(stored.map((u) => cache.delete(u)));
    if (err instanceof DownloadError) throw err;
    throw new DownloadError(err instanceof Error ? err.message : String(err));
  }
  const index = readIndex();
  const book = index[manifest.id] ?? { title: manifest.title, author: manifest.author, cover: manifest.cover, chapters: {} };
  book.chapters[chapterId] = { title: chapter.title, bytes, at: new Date().toISOString(), ...(hasAudio(chapter) ? {} : { textOnly: true }) };
  index[manifest.id] = book;
  writeIndex(index);
  if (navigator.storage?.persist) void navigator.storage.persist();
}

/** Removes a downloaded Chapter; the manifest and cover go with the last Chapter of a Book. */
export async function removeChapter(manifest: PublishedManifest, chapterId: string): Promise<void> {
  const cache = await caches.open(OFFLINE_CACHE);
  const urls = new Set(chapterUrls(manifest, chapterId));
  // Also remove files of an older publication of this Chapter that the current manifest no longer lists.
  const root = fileUrl(manifest.id, '');
  const stems = [`${root}chapters/${chapterId}.json`, `${root}audio/${chapterId}-`, `${root}timing/${chapterId}-`];
  try {
    for (const req of await cache.keys()) {
      if (stems.some((stem) => req.url.includes(stem))) urls.add(new URL(req.url).pathname);
    }
  } catch {
    // listing is best effort
  }
  await Promise.all([...urls].map((u) => cache.delete(u)));
  const index = readIndex();
  const book = index[manifest.id];
  if (!book) return;
  delete book.chapters[chapterId];
  if (Object.keys(book.chapters).length === 0) {
    delete index[manifest.id];
    await cache.delete(manifestUrl(manifest.id));
    if (manifest.cover) await cache.delete(fileUrl(manifest.id, manifest.cover));
  }
  writeIndex(index);
}

/** A playable URL for audio: a blob URL from the offline copy, or the network URL. */
export async function audioSource(url: string): Promise<{ src: string; revoke: () => void; from: 'download' | 'network' }> {
  if (typeof caches !== 'undefined') {
    try {
      const hit = await (await caches.open(OFFLINE_CACHE)).match(url);
      if (hit) {
        // Typed here and not only on download: copies stored earlier keep the type Storage answered with.
        const blob = await hit.blob();
        const objectUrl = URL.createObjectURL(blob.slice(0, blob.size, AUDIO_TYPE));
        return { src: objectUrl, revoke: () => URL.revokeObjectURL(objectUrl), from: 'download' };
      }
    } catch {
      // fall back to the network
    }
  }
  return { src: url, revoke: () => {}, from: 'network' };
}
