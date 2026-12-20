import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ChapterRef } from '../api/library';
import type { Place, Progress } from '../api/progress';
import {
  adoptRevision, deviceLabel, flushPending, keepLocal, placeAt, readPending, readRevision, resolvePlace, savePlace,
} from './progress';

const part = (index: number, durationSeconds: number) => ({ index, audio: '', timing: '', durationSeconds, size: 1, firstSentence: '', lastSentence: '' });
const chapter: ChapterRef = { id: 'cccccccccccc', title: 'One', durationSeconds: 100, parts: [part(1, 60), part(2, 40)] };
const sentences = [
  { id: 'a', start: 0, end: 20 },
  { id: 'b', start: 20, end: 60 },
  { id: 'c', start: 60, end: 100 },
];

beforeEach(() => localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

const server = (rev: number): Progress => ({ bookId: 'aaaaaaaaaaaa', revision: rev, device: 'x', updatedAt: '' });
const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });

describe('places', () => {
  it('builds a place from the chapter time', () => {
    expect(placeAt(chapter, 75, sentences, 2)).toEqual({ chapterId: chapter.id, part: 2, offset: 15, sentenceId: 'c', sentenceIndex: 2 });
    expect(placeAt(chapter, 0, sentences, -1)).toEqual({ chapterId: chapter.id, part: 1, offset: 0, sentenceId: undefined, sentenceIndex: 0 });
  });

  it('resolves a place, also after a republish', () => {
    const at = (over: Partial<Place>): Place => ({ chapterId: chapter.id, part: 1, offset: 0, sentenceIndex: 0, ...over });
    expect(resolvePlace(at({ part: 2, offset: 15, sentenceId: 'c' }), chapter, sentences)).toBe(75); // exact
    expect(resolvePlace(at({ part: 1, offset: 5, sentenceId: 'c' }), chapter, sentences)).toBe(60); // audio moved: sentence start
    expect(resolvePlace(at({ sentenceId: 'gone', sentenceIndex: 1 }), chapter, sentences)).toBe(20); // by index
    expect(resolvePlace(at({ sentenceId: 'gone', sentenceIndex: 99 }), chapter, sentences)).toBe(60); // clamped
    expect(resolvePlace(at({ part: 2, offset: 10 }), chapter, [])).toBe(70); // raw
    expect(resolvePlace(at({ part: 2, offset: 10, sentenceIndex: 0 }), chapter, sentences)).toBe(70); // no sentence to anchor to
    expect(resolvePlace(at({ part: 9, offset: 10 }), chapter, [])).toBe(10); // unknown part falls back to the first
    expect(resolvePlace(at({ part: 2, offset: 500 }), chapter, [])).toBe(100); // beyond the end is clamped
  });
});

describe('device label', () => {
  it('is created once and kept', () => {
    const a = deviceLabel();
    expect(a).toMatch(/^[A-Za-z]+ [a-z0-9]+$/);
    expect(deviceLabel()).toBe(a);
  });
});

describe('saving', () => {
  const id = 'aaaaaaaaaaaa';
  const place: Place = { chapterId: chapter.id, part: 1, offset: 3, sentenceIndex: 0 };

  it('stores the new revision on success', async () => {
    const f = vi.fn(async () => json(200, server(4)));
    vi.stubGlobal('fetch', f);
    localStorage.setItem(`audiobook.rev.${id}`, '3');
    const out = await savePlace(id, { stopped: place });
    expect(out.kind).toBe('saved');
    expect(readRevision(id)).toBe(4);
    const sent = JSON.parse((f.mock.calls[0] as unknown as [string, RequestInit])[1].body as string);
    expect(sent).toMatchObject({ revision: 3, stopped: place });
    expect(readPending(id)).toBeNull();
  });

  it('queues the latest place offline and replays it', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('offline'); }));
    expect((await savePlace(id, { stopped: place })).kind).toBe('queued');
    expect((await savePlace(id, { interaction: place, stopped: { ...place, offset: 9 } })).kind).toBe('queued');
    expect(readPending(id)).toEqual({ stopped: { ...place, offset: 9 }, interaction: place });

    vi.stubGlobal('fetch', vi.fn(async () => json(200, server(1))));
    expect((await flushPending(id))?.kind).toBe('saved');
    expect(readPending(id)).toBeNull();
    expect(await flushPending(id)).toBeNull();
  });

  it('reports a conflict and keeps the place queued until the Listener decides', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => json(409, { error: 'x', current: server(7) })));
    const out = await savePlace(id, { stopped: place });
    expect(out).toMatchObject({ kind: 'conflict', current: { revision: 7 } });
    expect(readPending(id)?.stopped).toEqual(place);

    keepLocal(id, 7);
    expect(readRevision(id)).toBe(7);
    expect(readPending(id)).not.toBeNull();

    adoptRevision(id, 7);
    expect(readPending(id)).toBeNull();
  });

  it('does not hide server errors', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => json(500, { error: 'boom' })));
    await expect(savePlace(id, { stopped: place })).rejects.toThrow('boom');
    expect(readPending(id)).toBeNull();
  });

  it('survives a broken queue', () => {
    localStorage.setItem(`audiobook.pending.${id}`, '{broken');
    expect(readPending(id)).toBeNull();
    localStorage.setItem(`audiobook.pending.${id}`, '{}');
    expect(readPending(id)).toBeNull();
  });
});
