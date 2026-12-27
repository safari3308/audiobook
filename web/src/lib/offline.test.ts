import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { PublishedManifest } from '../api/library';
import {
  DownloadError, audioSource, chapterUrls, downloadChapter, isDownloaded, isOutOfDate, readIndex, removeChapter, totalBytes,
} from './offline';

class FakeCache {
  store = new Map<string, Response>();
  async put(url: string, res: Response) { this.store.set(url, res.clone()); }
  async match(url: string) { return this.store.get(url)?.clone(); }
  async delete(url: string) { return this.store.delete(url); }
  async keys() { return [...this.store.keys()].map((u) => new Request(`http://localhost${u}`)); }
}

const manifest: PublishedManifest = {
  id: 'b1', title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi', voice: 'v', cover: 'cover.png', publishedAt: '', durationSeconds: 100,
  chapters: [
    { id: 'c1', title: 'Một', durationSeconds: 60, parts: [
      { index: 1, audio: 'audio/c1-01.m4a', timing: 'timing/c1-01.json', durationSeconds: 30, size: 1, firstSentence: '', lastSentence: '' },
      { index: 2, audio: 'audio/c1-02.m4a', timing: 'timing/c1-02.json', durationSeconds: 30, size: 1, firstSentence: '', lastSentence: '' },
    ] },
    { id: 'c2', title: 'Hai', durationSeconds: 40, parts: [
      { index: 1, audio: 'audio/c2-01.m4a', timing: 'timing/c2-01.json', durationSeconds: 40, size: 1, firstSentence: '', lastSentence: '' },
    ] },
  ],
};

let cache: FakeCache;

beforeEach(() => {
  localStorage.clear();
  cache = new FakeCache();
  vi.stubGlobal('caches', { open: async () => cache });
  vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(`body:${url}`, { status: 200, headers: { 'Content-Type': 'audio/mp4' } })));
  URL.createObjectURL = vi.fn(() => 'blob:fake');
  URL.revokeObjectURL = vi.fn();
});
afterEach(() => vi.unstubAllGlobals());

describe('offline downloads', () => {
  it('lists the files of a chapter', () => {
    expect(chapterUrls(manifest, 'c1')).toHaveLength(5);
    expect(chapterUrls(manifest, 'c1')[1]).toBe('/api/library/books/b1/files/audio/c1-01.m4a');
    expect(chapterUrls(manifest, 'nope')).toEqual([]);
  });

  it('downloads a chapter, tracks it and reports progress', async () => {
    const progress: number[] = [];
    await downloadChapter(manifest, 'c1', (done) => progress.push(done));
    expect(progress).toEqual([1, 2, 3, 4, 5]);
    expect(isDownloaded('b1', 'c1')).toBe(true);
    expect(isDownloaded('b1', 'c2')).toBe(false);
    expect(readIndex().b1.title).toBe('Dế Mèn');
    expect(totalBytes()).toBeGreaterThan(0);
    expect(cache.store.has('/api/library/books/b1')).toBe(true);
    expect(cache.store.has('/api/library/books/b1/files/cover.png')).toBe(true);
  });

  it('stores nothing when one file fails', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) =>
      url.includes('c1-02') ? new Response('', { status: 500 }) : new Response('x', { status: 200 })));
    await expect(downloadChapter(manifest, 'c1')).rejects.toBeInstanceOf(DownloadError);
    expect(cache.store.size).toBe(0);
    expect(isDownloaded('b1', 'c1')).toBe(false);
  });

  it('wraps network errors and rejects unknown chapters', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('offline'); }));
    await expect(downloadChapter(manifest, 'c1')).rejects.toThrow('offline');
    await expect(downloadChapter(manifest, 'zzz')).rejects.toThrow('Chapter not found');
    vi.stubGlobal('fetch', vi.fn(async () => { throw 'plain'; }));
    await expect(downloadChapter(manifest, 'c1')).rejects.toBeInstanceOf(DownloadError);
  });

  it('removes a chapter, and the manifest with the last one', async () => {
    await downloadChapter(manifest, 'c1');
    await downloadChapter(manifest, 'c2');
    await removeChapter(manifest, 'c1');
    expect(isDownloaded('b1', 'c1')).toBe(false);
    expect(isDownloaded('b1', 'c2')).toBe(true);
    expect(cache.store.has('/api/library/books/b1')).toBe(true);
    await removeChapter(manifest, 'c2');
    expect(readIndex()).toEqual({});
    expect(cache.store.size).toBe(0);
    await removeChapter(manifest, 'c2'); // already gone: no error
  });

  it('keeps a good copy when downloaded again, and removes files of an older publication', async () => {
    await downloadChapter(manifest, 'c1');
    const before = cache.store.size;
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('offline'); }));
    await downloadChapter(manifest, 'c1'); // already stored: no network, no change
    expect(cache.store.size).toBe(before);
    await cache.put('/api/library/books/b1/files/audio/c1-07.m4a', new Response('old'));
    await removeChapter(manifest, 'c1');
    expect(cache.store.has('/api/library/books/b1/files/audio/c1-07.m4a')).toBe(false);
    expect(cache.store.size).toBe(0);
  });

  it('survives a broken index', () => {
    localStorage.setItem('audiobook.downloads', '{not json');
    expect(readIndex()).toEqual({});
    expect(isDownloaded('b1', 'c1')).toBe(false);
  });

  it('plays from the cache when downloaded and from the network otherwise', async () => {
    await downloadChapter(manifest, 'c1');
    const hit = await audioSource('/api/library/books/b1/files/audio/c1-01.m4a');
    expect(hit.src).toBe('blob:fake');
    hit.revoke();
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:fake');
    const miss = await audioSource('/api/library/books/b1/files/audio/c2-01.m4a');
    expect(miss.src).toBe('/api/library/books/b1/files/audio/c2-01.m4a');
    miss.revoke();
    vi.stubGlobal('caches', undefined);
    expect((await audioSource('/x')).src).toBe('/x');
  });
});

describe('the type of downloaded audio', () => {
  const url = '/api/library/books/b1/files/audio/c2-01.m4a';
  const generic = () =>
    vi.fn(async () => new Response('x', { status: 200, headers: { 'Content-Type': 'application/octet-stream' } }));

  it('is stored as AAC whatever Storage answers', async () => {
    vi.stubGlobal('fetch', generic());
    await downloadChapter(manifest, 'c2');
    expect(cache.store.get(url)!.headers.get('Content-Type')).toBe('audio/mp4');
    expect(cache.store.get('/api/library/books/b1/files/timing/c2-01.json')!.headers.get('Content-Type')).toBe('application/octet-stream');
  });

  it.each(['application/octet-stream', 'binary/octet-stream', ''])('plays a copy stored as "%s"', async (type) => {
    await cache.put(url, new Response('audio', { headers: { 'Content-Type': type } }));
    await audioSource(url);
    const blob = vi.mocked(URL.createObjectURL).mock.calls[0][0] as Blob;
    expect(blob.type).toBe('audio/mp4');
    expect(await blob.text()).toBe('audio');
  });
});

describe('a republish that adds an Introduction', () => {
  it('keeps the downloaded Chapter playable and caches the new details', async () => {
    await downloadChapter(manifest, 'c2');
    const intro = { id: 'c0', title: 'Giới thiệu', durationSeconds: 5, parts: [{ index: 1, audio: 'audio/c0-01.m4a', timing: 'timing/c0-01.json', durationSeconds: 5, size: 1, firstSentence: '', lastSentence: '' }] };
    const next: PublishedManifest = { ...manifest, credits: 'Nguồn: x', chapters: [intro, ...manifest.chapters] };
    expect(chapterUrls(next, 'c2')).toEqual(chapterUrls(manifest, 'c2'));
    expect(isDownloaded('b1', 'c2')).toBe(true);
    expect(isDownloaded('b1', 'c0')).toBe(false);
    await downloadChapter(next, 'c0');
    expect(await (await cache.match('/api/library/books/b1'))!.text()).toContain('body:');
    expect(isDownloaded('b1', 'c2')).toBe(true);
  });
});

describe('downloads of text', () => {
  const [first, second] = manifest.chapters;
  const textOnly: PublishedManifest = { ...manifest, chapters: [first, { ...second, durationSeconds: 0, parts: [], noAudio: 'later' }] };
  const text = '/api/library/books/b1/files/chapters/c2.json';
  const audio = '/api/library/books/b1/files/audio/c2-01.m4a';
  // A string for the Blob: jsdom's Blob is not one that Node's Response can read back.
  const reply = (body: string, status = 200) => ({ ok: status === 200, status, headers: new Headers(), blob: async () => body }) as unknown as Response;
  const answer = (body: string) =>
    vi.stubGlobal('fetch', vi.fn(async (url: string) => (url.endsWith('/b1') || url.endsWith('cover.png') ? new Response(body) : reply(body))));
  const stored = async (url: string) => (await cache.match(url))?.text();

  it('stores the text of a Chapter without audio and says so in the index', async () => {
    await downloadChapter(textOnly, 'c2');
    expect(readIndex().b1.chapters.c2.textOnly).toBe(true);
    expect(cache.store.has(text)).toBe(true);
    expect(cache.store.has(audio)).toBe(false);
    expect(isOutOfDate('b1', textOnly.chapters[1])).toBe(false);
    expect(isOutOfDate('b1', second)).toBe(true);
  });

  it('keeps an entry from before as one with audio', async () => {
    localStorage.setItem('audiobook.downloads', JSON.stringify({ b1: { title: 'T', author: 'A', chapters: { c2: { title: 'Hai', bytes: 1, at: '' } } } }));
    expect(isOutOfDate('b1', second)).toBe(false);
    expect(isOutOfDate('b1', textOnly.chapters[1])).toBe(true);
    await downloadChapter(manifest, 'c2');
    expect(cache.store.size).toBe(0);
  });

  it('downloads the audio that has arrived, and replaces the text', async () => {
    answer('old');
    await downloadChapter(textOnly, 'c2');
    answer('new');
    await downloadChapter(manifest, 'c2');
    expect(readIndex().b1.chapters.c2.textOnly).toBeUndefined();
    expect(await stored(text)).toBe('new');
    expect(await stored(audio)).toBe('new');
  });

  it('keeps the stored text when the audio fails', async () => {
    answer('old');
    await downloadChapter(textOnly, 'c2');
    vi.stubGlobal('fetch', vi.fn(async (url: string) => reply('new', url.includes('timing/') ? 500 : 200)));
    await expect(downloadChapter(manifest, 'c2')).rejects.toBeInstanceOf(DownloadError);
    expect(readIndex().b1.chapters.c2.textOnly).toBe(true);
    expect(await stored(text)).toBe('old');
    expect(cache.store.has(audio)).toBe(false);
  });

  it('keeps a text when something after it fails', async () => {
    answer('old');
    await downloadChapter(textOnly, 'c2');
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url === '/api/library/books/b1') throw new TypeError('offline');
      return reply('new');
    }));
    await expect(downloadChapter(manifest, 'c2')).rejects.toBeInstanceOf(DownloadError);
    expect(cache.store.has(text)).toBe(true);
    expect(cache.store.has(audio)).toBe(false);
  });
});
