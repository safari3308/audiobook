import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ChapterRef } from '../api/library';
import type { Place, Progress } from '../api/progress';
import {
  clearLocalProgress, rememberListener, seeServer,
  savesSettled, lastPlaces, resetSaves, adoptRevision, deviceLabel, flushPending, keepLocal, placeAt, readPending, readRevision, resolvePlace, savePlace,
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

describe('serial saves and listeners', () => {
  const id = 'aaaaaaaaaaaa';
  const place: Place = { chapterId: chapter.id, part: 1, offset: 3, sentenceIndex: 0 };

  it('runs saves of one Book one after the other with the fresh revision', async () => {
    let revision = 0;
    const seen: number[] = [];
    vi.stubGlobal('fetch', vi.fn(async (_u: string, init?: RequestInit) => {
      const body = JSON.parse(init?.body as string);
      seen.push(body.revision);
      await new Promise((r) => setTimeout(r, 10));
      if (body.revision !== revision) return json(409, { error: 'x', current: server(revision) });
      revision++;
      return json(200, server(revision));
    }));
    const outcomes = await Promise.all([savePlace(id, { stopped: place }), savePlace(id, { stopped: place }), savePlace(id, { interaction: place })]);
    expect(seen).toEqual([0, 1, 2]);
    expect(outcomes.map((o) => o.kind)).toEqual(['saved', 'saved', 'saved']);
  });

  it('a failed save does not block the next one', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => json(500, { error: 'boom' })));
    await expect(savePlace(id, { stopped: place })).rejects.toThrow();
    vi.stubGlobal('fetch', vi.fn(async () => json(200, server(1))));
    expect((await savePlace(id, { stopped: place })).kind).toBe('saved');
  });

  it('opening a Book never lowers the revision this device holds', async () => {
    localStorage.setItem(`audiobook.rev.${id}`, '5');
    await seeServer(id, 3);
    expect(readRevision(id)).toBe(5);
    await seeServer(id, 8);
    expect(readRevision(id)).toBe(8);
  });

  it('does not take the server revision over a queued place', async () => {
    localStorage.setItem(`audiobook.rev.${id}`, '1');
    localStorage.setItem(`audiobook.pending.${id}`, JSON.stringify({ stopped: place }));
    await seeServer(id, 9);
    expect(readRevision(id)).toBe(1);
  });

  it('a save over a reset server is over only when its second try is', async () => {
    let second: (r: Response) => void = () => {};
    let calls = 0;
    vi.stubGlobal('fetch', vi.fn(async () => (++calls === 1 ? json(409, { error: 'x', current: server(0) }) : new Promise<Response>((r) => (second = r)))));
    const outcome = savePlace(id, { stopped: place });
    let over = false;
    void savesSettled(1000, id).then(() => (over = true));
    await vi.waitFor(() => expect(calls).toBe(2));
    expect(over).toBe(false);
    second(json(200, server(1)));
    expect((await outcome).kind).toBe('saved');
    await vi.waitFor(() => expect(over).toBe(true));
  });

  it('another Listener on the same browser starts clean', () => {
    rememberListener('u1');
    localStorage.setItem(`audiobook.rev.${id}`, '5');
    localStorage.setItem(`audiobook.pending.${id}`, JSON.stringify({ stopped: place }));
    localStorage.setItem('audiobook.speed', '1.5');
    rememberListener('u1');
    expect(readRevision(id)).toBe(5);
    rememberListener('u2');
    expect(readRevision(id)).toBe(0);
    expect(readPending(id)).toBeNull();
    expect(localStorage.getItem('audiobook.speed')).toBe('1.5');
    localStorage.setItem(`audiobook.rev.${id}`, '2');
    clearLocalProgress();
    expect(readRevision(id)).toBe(0);
  });
});

describe('a republish that adds an Introduction', () => {
  it('leaves the place in the same Chapter and Sentence, at the same time', () => {
    const chapter = { id: 'c2', title: 'Hai', durationSeconds: 60, parts: [{ index: 1, audio: 'a', timing: 't', durationSeconds: 60, firstSentence: 'p0s0', lastSentence: 'p0s2', sentenceCount: 3, size: 1 }] };
    const at = (shift: number) => [0, 1, 2].map((i) => ({ id: `p0s${i}`, start: shift + i * 20, end: shift + i * 20 + 20 }));
    const place = { chapterId: 'c2', part: 1, offset: 25, sentenceId: 'p0s1', sentenceIndex: 1 };
    expect(resolvePlace(place, chapter, at(0) as never)).toBe(25);
    // Audio that was narrated again moves the Sentence; the place follows the Sentence, not the second.
    expect(resolvePlace(place, chapter, at(10) as never)).toBe(30);
  });
});

describe('the places this device remembers', () => {
  const id = 'aaaaaaaaaaaa';
  const a: Place = { chapterId: chapter.id, part: 1, offset: 3, sentenceIndex: 0 };
  const b: Place = { ...a, offset: 9 };
  const answer = (rev: number, places: object): Progress => ({ ...server(rev), ...places });
  const offline = () => vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('offline'); }));
  beforeEach(resetSaves);

  it('knows nothing of a Book it has not seen', () => {
    expect(lastPlaces(id)).toBeNull();
    localStorage.setItem(`audiobook.place.${id}`, '{broken');
    expect(lastPlaces(id)).toBeNull();
  });

  it('keeps what it saved, after it is sent', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => json(200, answer(1, { stopped: a, interaction: a }))));
    await savePlace(id, { stopped: a, interaction: a });
    expect(readPending(id)).toBeNull();
    expect(lastPlaces(id)).toEqual({ stopped: a, interaction: a });
  });

  it('keeps what is queued and what failed, a missing place leaving the known one', async () => {
    offline();
    await savePlace(id, { interaction: a, stopped: a });
    await savePlace(id, { stopped: b });
    expect(lastPlaces(id)).toEqual({ interaction: a, stopped: b });

    localStorage.clear();
    vi.stubGlobal('fetch', vi.fn(async () => json(500, { error: 'boom' })));
    await expect(savePlace(id, { stopped: b })).rejects.toThrow();
    expect(lastPlaces(id)).toEqual({ stopped: b });
  });

  it('has the place of a save that waits behind one that hangs', () => {
    vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>(() => {})));
    void savePlace(id, { stopped: a });
    void savePlace(id, { stopped: b });
    expect(lastPlaces(id)).toEqual({ stopped: b });
  });

  it('keeps both sides of a conflict, the queued one first, and the other once accepted', async () => {
    const theirs = answer(7, { stopped: b, interaction: b });
    vi.stubGlobal('fetch', vi.fn(async () => json(409, { error: 'x', current: theirs })));
    await savePlace(id, { stopped: a });
    expect(lastPlaces(id)).toEqual({ stopped: a, interaction: b });
    adoptRevision(id, 7, theirs);
    expect(lastPlaces(id)).toEqual({ stopped: b, interaction: b });
  });

  it('takes the answer of the server on opening a Book, unless it is older or has no place', async () => {
    await seeServer(id, 5, { stopped: a });
    expect(lastPlaces(id)).toEqual({ stopped: a });
    await seeServer(id, 4, { stopped: b });
    await seeServer(id, 6, {});
    expect(lastPlaces(id)).toEqual({ stopped: a });
    await seeServer(id, 6, { interaction: b });
    expect(lastPlaces(id)).toEqual({ interaction: b });
  });

  it('forgets on sign-out and for another Listener, also against a late answer', async () => {
    rememberListener('u1');
    let release: (r: Response) => void = () => {};
    vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>((r) => (release = r))));
    const save = savePlace(id, { stopped: a });
    await vi.waitFor(() => expect(fetch).toHaveBeenCalled());
    const waiting = savePlace(id, { stopped: b });
    const late = seeServer(id, 9, { stopped: b });
    rememberListener('u2');
    expect(lastPlaces(id)).toBeNull();
    release(json(200, answer(1, { stopped: a })));
    await save;
    expect(localStorage.getItem(`audiobook.place.${id}`)).toBeNull();
    await vi.waitFor(() => expect(fetch).toHaveBeenCalledTimes(2));
    release(json(200, answer(2, { stopped: b })));
    await Promise.all([waiting, late]);
    expect(localStorage.getItem(`audiobook.place.${id}`)).toBeNull();
  });

  it('saves even when the storage is full', async () => {
    const real = Storage.prototype.setItem;
    const spy = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(function (this: Storage, key: string, value: string) {
      if (key.startsWith('audiobook.place.')) throw new DOMException('full', 'QuotaExceededError');
      real.call(this, key, value);
    });
    vi.stubGlobal('fetch', vi.fn(async () => json(200, server(1))));
    expect((await savePlace(id, { stopped: a })).kind).toBe('saved');
    spy.mockRestore();
  });
});
