import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ChapterRef } from '../api/library';
import type { Place, Progress } from '../api/progress';
import {
  clearLocalProgress, rememberedRecord, rememberListener, rememberServer, seeServer,
  savesSettled, lastPlaces, resetSaves, unseenRecord, writeRevision, adoptRevision, deviceLabel, flushPending, keepLocal, placeAt, readPending, readRevision, resolvePlace, savePlace,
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

  it.each([401, 408, 429, 500, 502, 503])('queues a place the server answered with %i, and still says so', async (status) => {
    vi.stubGlobal('fetch', vi.fn(async () => json(status, { error: 'boom' })));
    await expect(savePlace(id, { interaction: place })).rejects.toThrow('boom');
    expect(readPending(id)).toEqual({ interaction: place });
  });

  it.each([400, 403, 413])('does not queue a place refused with %i', async (status) => {
    vi.stubGlobal('fetch', vi.fn(async () => json(status, { error: 'boom' })));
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

  it('remembers what a page was told without taking its revision', async () => {
    await rememberServer(id, 5, { stopped: a });
    expect(lastPlaces(id)).toEqual({ stopped: a });
    expect(readRevision(id)).toBe(0);
  });

  it('keeps the revision of what the server said, and drops it for a place made here', async () => {
    await rememberServer(id, 9, { stopped: a });
    expect(rememberedRecord(id)).toEqual({ revision: 9, stopped: a });
    expect(lastPlaces(id)).toEqual({ stopped: a });
    // Refused for good, so not queued: still a place that no revision was seen for.
    vi.stubGlobal('fetch', vi.fn(async () => json(400, { error: 'no' })));
    await expect(savePlace(id, { stopped: b })).rejects.toThrow();
    expect(readPending(id)).toBeNull();
    expect(rememberedRecord(id)).toBeNull();
    expect(lastPlaces(id)).toEqual({ stopped: b });
  });

  it('has no record for a queued place, nor for an entry without a revision', async () => {
    localStorage.setItem(`audiobook.place.${id}`, JSON.stringify({ stopped: a }));
    expect(rememberedRecord(id)).toBeNull();
    expect(lastPlaces(id)).toEqual({ stopped: a });
    await rememberServer(id, 9, { stopped: a });
    localStorage.setItem(`audiobook.pending.${id}`, JSON.stringify({ stopped: b }));
    expect(rememberedRecord(id)).toBeNull();
  });

  describe('a newer record written by this device', () => {
    const mine = () => answer(9, { device: deviceLabel(), stopped: b, interaction: b });

    it('raises no question while the device remembers taking part, and asks after a sign-out', async () => {
      writeRevision(id, 4);
      expect(await unseenRecord(id, mine())).toBe(false);
      clearLocalProgress();
      expect(await unseenRecord(id, mine())).toBe(true);
    });

    it('is not saved over silently after a sign-out', async () => {
      writeRevision(id, 9);
      clearLocalProgress();
      const put = vi.fn(async () => json(409, { error: 'x', current: mine() }));
      vi.stubGlobal('fetch', put);
      expect(await savePlace(id, { stopped: a, interaction: a })).toMatchObject({ kind: 'conflict' });
      expect(put).toHaveBeenCalledOnce();
      expect(readRevision(id)).toBe(0);
    });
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

  it('keeps its own places over a conflict, and takes the other ones once accepted', async () => {
    const theirs = answer(7, { stopped: b, interaction: b });
    vi.stubGlobal('fetch', vi.fn(async () => json(409, { error: 'x', current: theirs })));
    await savePlace(id, { stopped: a });
    // The other device's places are not mixed in while the question is open.
    expect(lastPlaces(id)).toEqual({ stopped: a });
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

  it.each([
    ['saved', () => json(200, answer(1, { stopped: a }))],
    ['refused as a conflict', () => json(409, { error: 'x', current: answer(7, { stopped: b }) })],
    ['refused by a reset server', () => json(409, { error: 'x', current: server(0) })],
    ['failed by the server', () => json(502, { error: 'boom' })],
    ['lost on the network', () => Promise.reject(new TypeError('offline'))],
  ])('forgets on sign-out: a save answered later as %s writes and sends nothing more', async (_, reply) => {
    rememberListener('u1');
    let release: () => void = () => {};
    const f = vi.fn(() => new Promise<Response>((resolve, reject) => (release = () => void Promise.resolve(reply()).then(resolve, reject))));
    vi.stubGlobal('fetch', f);
    const save = savePlace(id, { stopped: a });
    await vi.waitFor(() => expect(f).toHaveBeenCalled());
    const waiting = savePlace(id, { stopped: b });
    const late = seeServer(id, 9, { stopped: b });
    rememberListener('u2');
    expect(lastPlaces(id)).toBeNull();
    // What the next Listener has queued and seen must survive too.
    localStorage.setItem(`audiobook.pending.${id}`, JSON.stringify({ stopped: b }));
    localStorage.setItem(`audiobook.rev.${id}`, '2');
    release();
    await expect(save).resolves.toEqual({ kind: 'forgotten' });
    await expect(waiting).resolves.toEqual({ kind: 'forgotten' });
    await late;
    expect(f).toHaveBeenCalledTimes(1);
    expect(readPending(id)).toEqual({ stopped: b });
    expect(readRevision(id)).toBe(2);
    expect(localStorage.getItem(`audiobook.place.${id}`)).toBeNull();
  });

  // O2
  it('sends the queue as it is when its turn comes', async () => {
    localStorage.setItem(`audiobook.pending.${id}`, JSON.stringify({ stopped: a, interaction: a }));
    const sent: unknown[] = [];
    vi.stubGlobal('fetch', vi.fn(async (_u: string, init?: RequestInit) => {
      sent.push(JSON.parse(String(init?.body)));
      return json(200, answer(sent.length, { stopped: b, interaction: b }));
    }));
    const save = savePlace(id, { stopped: b, interaction: b });
    const flush = flushPending(id);
    expect((await save).kind).toBe('saved');
    expect(await flush).toBeNull();
    expect(sent).toHaveLength(1);
    expect(lastPlaces(id)).toEqual({ stopped: b, interaction: b });
  });

  // G2
  it('takes the places of the server beside a queue only at the revision this device saw', async () => {
    localStorage.setItem(`audiobook.rev.${id}`, '3');
    localStorage.setItem(`audiobook.pending.${id}`, JSON.stringify({ stopped: a }));
    await seeServer(id, 4, { stopped: b, interaction: b });
    await seeServer(id, 2, { stopped: b, interaction: b });
    expect(lastPlaces(id)).toEqual({ stopped: a });
    await seeServer(id, 3, { stopped: b, interaction: b });
    expect(lastPlaces(id)).toEqual({ stopped: a, interaction: b });
    expect(readRevision(id)).toBe(3);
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
