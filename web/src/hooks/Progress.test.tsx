import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import type { ChapterRef, PublishedManifest } from '../api/library';
import type { Place, Progress } from '../api/progress';
import { lastPlaces, readPending, readRevision } from '../lib/progress';
import { resetPlaybackTimers, usePlaybackTimers } from './usePlaybackTimers';
import { SAVE_EVERY_MS, useProgress } from './useProgress';

const part = (index: number, durationSeconds: number) => ({ index, audio: '', timing: '', durationSeconds, size: 1, firstSentence: '', lastSentence: '' });
const chapter: ChapterRef = { id: 'cccccccccccc', title: 'One', durationSeconds: 100, parts: [part(1, 60), part(2, 40)] };
const manifest = { id: 'aaaaaaaaaaaa', title: 'Book', author: 'A', language: 'vi', voice: 'v', publishedAt: '', durationSeconds: 100, chapters: [chapter] } as PublishedManifest;
const sentences = [{ id: 's1', start: 0, end: 50 }, { id: 's2', start: 50, end: 100 }];
const here = (offset: number): Place => ({ chapterId: chapter.id, part: 1, offset, sentenceIndex: 0 });
const stored = (rev: number, over: Partial<Progress> = {}): Progress => ({ bookId: manifest.id, revision: rev, device: 'tablet 1', updatedAt: '', ...over });
const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });

beforeEach(() => {
  localStorage.clear();
  resetPlaybackTimers();
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('usePlaybackTimers', () => {
  function setup(playing = true) {
    vi.useFakeTimers();
    let clock = 1_000_000;
    const stop = vi.fn(async () => {});
    const view = renderHook((p: { playing: boolean }) => usePlaybackTimers({ playing: p.playing, stop, now: () => clock }), { initialProps: { playing } });
    const advance = (ms: number) => {
      clock += ms;
      act(() => vi.advanceTimersByTime(1000));
    };
    return { view, stop, advance, tick: (ms: number) => { clock += ms; } };
  }

  it('stops at the sleep deadline and reports why', async () => {
    const { view, stop, advance } = setup();
    act(() => view.result.current.startSleep(5));
    expect(view.result.current.sleep?.kind).toBe('minutes');
    expect(view.result.current.secondsLeft).toBe(300);
    advance(60_000);
    expect(view.result.current.secondsLeft).toBe(240);
    expect(stop).not.toHaveBeenCalled();
    advance(240_000);
    await vi.waitFor(() => expect(stop).toHaveBeenCalledWith('sleep'));
    await vi.waitFor(() => expect(view.result.current.stoppedBy).toBe('sleep'));
    expect(view.result.current.sleep).toBeNull();
  });

  it('pauses after the unattended cap, and any touch starts the count again', async () => {
    const { view, stop, advance } = setup();
    advance(59 * 60_000);
    expect(stop).not.toHaveBeenCalled();
    act(() => { document.dispatchEvent(new Event('pointerdown')); });
    advance(59 * 60_000);
    expect(stop).not.toHaveBeenCalled();
    advance(2 * 60_000);
    await vi.waitFor(() => expect(stop).toHaveBeenCalledWith('cap'));
    await vi.waitFor(() => expect(view.result.current.stoppedBy).toBe('cap'));
  });

  it('honours the cap setting', async () => {
    localStorage.setItem('audiobook.cap', '30');
    const { stop, advance } = setup();
    advance(31 * 60_000);
    await vi.waitFor(() => expect(stop).toHaveBeenCalledWith('cap'));
  });

  it('does nothing while audio is not playing', () => {
    const { stop, advance } = setup(false);
    advance(2 * 60 * 60_000);
    expect(stop).not.toHaveBeenCalled();
  });

  it('stops at the end of the chapter when asked', () => {
    const { view } = setup();
    expect(view.result.current.chapterEnded()).toBe(false);
    act(() => view.result.current.startSleep('chapter'));
    let result = false;
    act(() => { result = view.result.current.chapterEnded(); });
    expect(result).toBe(true);
    expect(view.result.current.stoppedBy).toBe('chapter');
    expect(view.result.current.sleep).toBeNull();
  });

  it('can be switched off, and a new play clears the note', async () => {
    const { view, advance } = setup();
    act(() => view.result.current.startSleep(5));
    act(() => view.result.current.startSleep(null));
    expect(view.result.current.sleep).toBeNull();
    advance(61 * 60_000);
    await vi.waitFor(() => expect(view.result.current.stoppedBy).toBe('cap'));
    view.rerender({ playing: false });
    view.rerender({ playing: true });
    expect(view.result.current.stoppedBy).toBeNull();
  });
});

describe('usePlaybackTimers across chapters and pauses', () => {
  function mount(playing: boolean, stop = vi.fn(async () => true as boolean | void)) {
    let clock = 1_000_000;
    const view = renderHook((p: { playing: boolean }) => usePlaybackTimers({ playing: p.playing, stop, now: () => clock }), { initialProps: { playing } });
    return { view, stop, advance: (ms: number) => { clock += ms; act(() => vi.advanceTimersByTime(1000)); }, jump: (ms: number) => { clock += ms; } };
  }

  it('keeps a Sleep Timer when the next chapter mounts a new player', () => {
    vi.useFakeTimers();
    const a = mount(true);
    act(() => a.view.result.current.startSleep(45));
    a.view.unmount();
    const b = mount(true);
    expect(b.view.result.current.sleep?.kind).toBe('minutes');
  });

  it('does not count scrolling, which the reader does by itself', async () => {
    vi.useFakeTimers();
    const { stop, advance } = mount(true);
    advance(59 * 60_000);
    act(() => { document.dispatchEvent(new Event('scroll')); });
    advance(2 * 60_000);
    await vi.waitFor(() => expect(stop).toHaveBeenCalledWith('cap'));
  });

  it('freezes a Sleep Timer while paused', async () => {
    vi.useFakeTimers();
    const { view, stop, advance, jump } = mount(true);
    act(() => view.result.current.startSleep(5));
    advance(60_000);
    view.rerender({ playing: false });
    jump(30 * 60_000); // paused for half an hour
    view.rerender({ playing: true });
    advance(1000);
    expect(stop).not.toHaveBeenCalled();
    expect(view.result.current.sleep).toMatchObject({ kind: 'minutes' });
    advance(4 * 60_000);
    await vi.waitFor(() => expect(stop).toHaveBeenCalledWith('sleep'));
  });

  it('freezes a timer set while paused until audio plays', async () => {
    vi.useFakeTimers();
    const { view, stop, advance, jump } = mount(false);
    act(() => view.result.current.startSleep(5));
    jump(20 * 60_000);
    view.rerender({ playing: true });
    advance(1000);
    expect(stop).not.toHaveBeenCalled();
  });

  it('drops an expired Sleep Timer when the Listener cancels the fade', async () => {
    vi.useFakeTimers();
    const { view, stop, advance } = mount(true, vi.fn(async () => false as boolean | void));
    act(() => view.result.current.startSleep(5));
    advance(5 * 60_000);
    await vi.waitFor(() => expect(stop).toHaveBeenCalledWith('sleep'));
    await vi.waitFor(() => expect(view.result.current.sleep).toBeNull());
    expect(view.result.current.stoppedBy).toBeNull();
    expect(view.result.current.isStopping()).toBe(false);
  });

  it('reports a fade in progress', async () => {
    vi.useFakeTimers();
    let release: (v: boolean) => void = () => {};
    const { view, advance } = mount(true, vi.fn(() => new Promise<boolean>((r) => { release = r; })));
    act(() => view.result.current.startSleep(5));
    advance(5 * 60_000);
    await vi.waitFor(() => expect(view.result.current.isStopping()).toBe(true));
    await act(async () => { release(true); });
    await vi.waitFor(() => expect(view.result.current.isStopping()).toBe(false));
    expect(view.result.current.stoppedBy).toBe('sleep');
  });
});

describe('useProgress', () => {
  function setup(fetchImpl: (url: string, init?: RequestInit) => Response | Promise<Response>, playing = false) {
    const f = vi.fn(async (url: string, init?: RequestInit) => fetchImpl(url, init));
    vi.stubGlobal('fetch', f);
    const pause = vi.fn();
    const view = renderHook((p: { playing: boolean; time: number }) => useProgress({ manifest, chapter, sentences, time: p.time, playing: p.playing, pause }), {
      initialProps: { playing, time: 10 },
    });
    return { view, f, pause };
  }
  function setupOffer(offerResume: boolean) {
    const f = vi.fn(async () => json(200, stored(2, { interaction: here(5) })));
    vi.stubGlobal('fetch', f);
    const view = renderHook(() => useProgress({ manifest, chapter, sentences, time: 0, playing: false, pause: () => {}, offerResume }));
    return { view, f };
  }
  const puts = (f: ReturnType<typeof vi.fn>) => f.mock.calls.filter((c) => (c[1] as RequestInit | undefined)?.method === 'PUT').map((c) => JSON.parse((c[1] as RequestInit).body as string));

  it('learns the server place and offers to resume', async () => {
    const server = stored(5, { interaction: here(12), stopped: here(40) });
    const { view } = setup(() => json(200, server));
    await waitFor(() => expect(view.result.current.offer).toEqual({ interaction: server.interaction, stopped: server.stopped }));
    expect(readRevision(manifest.id)).toBe(5);
    act(() => view.result.current.dismissOffer());
    expect(view.result.current.offer).toBeNull();
  });

  it('has no offer for a new book', async () => {
    const { view, f } = setup(() => json(404, { error: 'none' }));
    await waitFor(() => expect(f).toHaveBeenCalled());
    expect(view.result.current.offer).toBeNull();
  });

  it('saves on every action and pauses nothing', async () => {
    const { view, f } = setup((url, init) => (init?.method === 'PUT' ? json(200, stored(1)) : json(404, {})));
    await waitFor(() => expect(f).toHaveBeenCalled());
    act(() => view.result.current.interact(70));
    await waitFor(() => expect(puts(f)).toHaveLength(1));
    const body = puts(f)[0];
    expect(body.interaction).toMatchObject({ chapterId: chapter.id, part: 2, offset: 10, sentenceId: 's2' });
    expect(body.stopped).toEqual(body.interaction);
    expect(readRevision(manifest.id)).toBe(1);
  });

  it('saves every 15 seconds while playing and when audio stops', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { view, f } = setup((url, init) => (init?.method === 'PUT' ? json(200, stored(1)) : json(404, {})), true);
    await vi.advanceTimersByTimeAsync(SAVE_EVERY_MS + 100);
    expect(puts(f).length).toBe(1);
    expect(puts(f)[0].interaction).toBeUndefined();
    view.rerender({ playing: false, time: 30 });
    await vi.advanceTimersByTimeAsync(100);
    expect(puts(f).length).toBe(2);
  });

  it('queues a place while offline', async () => {
    const { view, f } = setup((url, init) => {
      if (init?.method === 'PUT') throw new TypeError('offline');
      return json(404, {});
    });
    await waitFor(() => expect(f).toHaveBeenCalled());
    act(() => view.result.current.interact());
    await waitFor(() => expect(readPending(manifest.id)).not.toBeNull());
  });

  it('sends a queued place when the device is back online', async () => {
    localStorage.setItem(`audiobook.pending.${manifest.id}`, JSON.stringify({ stopped: here(3) }));
    const { f } = setup((url, init) => (init?.method === 'PUT' ? json(200, stored(2)) : json(404, {})));
    await waitFor(() => expect(puts(f)).toHaveLength(1));
    expect(readPending(manifest.id)).toBeNull();
    localStorage.setItem(`audiobook.pending.${manifest.id}`, JSON.stringify({ stopped: here(4) }));
    act(() => { window.dispatchEvent(new Event('online')); });
    await waitFor(() => expect(puts(f)).toHaveLength(2));
  });

  it('pauses and asks when another device is ahead, then lets the Listener choose', async () => {
    const other = stored(9, { device: 'phone 2', interaction: here(55) });
    const { view, pause, f } = setup((url, init) => (init?.method === 'PUT' ? json(409, { error: 'x', current: other }) : json(404, {})));
    await waitFor(() => expect(f).toHaveBeenCalled());
    act(() => view.result.current.interact());
    await waitFor(() => expect(view.result.current.conflict).toEqual(other));
    expect(pause).toHaveBeenCalled();
    // While the question is open nothing else is sent.
    const before = puts(f).length;
    act(() => view.result.current.interact());
    expect(puts(f).length).toBe(before);

    let place: Place | null = null;
    act(() => { place = view.result.current.acceptOther(); });
    expect(place).toEqual(here(55));
    expect(readRevision(manifest.id)).toBe(9);
    expect(view.result.current.conflict).toBeNull();
  });

  it('keeps this device place with the fresh revision', async () => {
    const other = stored(9, { stopped: here(55) });
    let mine = false;
    const { view, f } = setup((url, init) => {
      if (init?.method !== 'PUT') return json(404, {});
      return mine ? json(200, stored(10)) : json(409, { error: 'x', current: other });
    });
    await waitFor(() => expect(f).toHaveBeenCalled());
    act(() => view.result.current.interact());
    await waitFor(() => expect(view.result.current.conflict).not.toBeNull());
    mine = true;
    act(() => view.result.current.keepMine());
    await waitFor(() => expect(readRevision(manifest.id)).toBe(10));
    expect(puts(f).at(-1).revision).toBe(9);
    expect(view.result.current.conflict).toBeNull();
    // Nothing to do without a conflict.
    act(() => view.result.current.keepMine());
    let none: Place | null = here(0);
    act(() => { none = view.result.current.acceptOther(); });
    expect(none).toBeNull();
  });

  it('shows a conflict found while sending the queue on open', async () => {
    localStorage.setItem(`audiobook.pending.${manifest.id}`, JSON.stringify({ stopped: here(3) }));
    const other = stored(4, { stopped: here(50) });
    const { view } = setup((url, init) => (init?.method === 'PUT' ? json(409, { error: 'x', current: other }) : json(200, other)));
    await waitFor(() => expect(view.result.current.conflict).toEqual(other));
    expect(view.result.current.offer).toBeNull();
  });

  it('does not make the Listener choose when the server has no place to show', async () => {
    let n = 0;
    const { view, f } = setup((url, init) => {
      if (init?.method !== 'PUT') return json(404, {});
      n++;
      return n === 1 ? json(409, { error: 'x', current: stored(0) }) : json(200, stored(1));
    });
    await waitFor(() => expect(f).toHaveBeenCalled());
    act(() => view.result.current.interact());
    await waitFor(() => expect(readRevision(manifest.id)).toBe(1));
    expect(view.result.current.conflict).toBeNull();
  });

  it('does not offer to resume when the Listener already chose where to be', async () => {
    const { view, f } = setupOffer(false);
    await waitFor(() => expect(f).toHaveBeenCalled());
    expect(view.result.current.offer).toBeNull();
  });

  it('offers what this device knows when the server cannot be reached, the queued place first', async () => {
    localStorage.setItem(`audiobook.place.${manifest.id}`, JSON.stringify({ interaction: here(5), stopped: here(8) }));
    localStorage.setItem(`audiobook.pending.${manifest.id}`, JSON.stringify({ stopped: here(20) }));
    const { view } = setup(() => Promise.reject(new TypeError('offline')));
    await waitFor(() => expect(view.result.current.offer).toEqual({ interaction: here(5), stopped: here(20) }));
  });

  it('offers nothing offline for a Book this device does not know, or a Chapter that is gone', async () => {
    const empty = setup(() => Promise.reject(new TypeError('offline')));
    await waitFor(() => expect(empty.f).toHaveBeenCalled());
    expect(empty.view.result.current.offer).toBeNull();
    empty.view.unmount();
    localStorage.setItem(`audiobook.place.${manifest.id}`, JSON.stringify({ stopped: { ...here(8), chapterId: 'gone' } }));
    const gone = setup(() => Promise.reject(new TypeError('offline')));
    await waitFor(() => expect(gone.f).toHaveBeenCalled());
    expect(gone.view.result.current.offer).toBeNull();
  });

  it('offers the queued place once it is sent, not the older one of the server', async () => {
    localStorage.setItem(`audiobook.pending.${manifest.id}`, JSON.stringify({ stopped: here(30) }));
    const { view } = setup((_, init) =>
      init?.method === 'PUT' ? json(200, stored(2, { stopped: here(30) })) : json(200, stored(1, { stopped: here(3) }))
    );
    await waitFor(() => expect(view.result.current.offer).toEqual({ stopped: here(30) }));
  });

  it.each([
    ['the network', () => { throw new TypeError('offline'); }],
    ['the server', () => json(502, { error: 'boom' })],
  ])('offers the queued place over the server one while %s does not take it', async (_, refuse) => {
    localStorage.setItem(`audiobook.rev.${manifest.id}`, '1');
    localStorage.setItem(`audiobook.pending.${manifest.id}`, JSON.stringify({ stopped: here(30) }));
    const { view } = setup((_, init) => (init?.method === 'PUT' ? refuse() : json(200, stored(1, { interaction: here(2), stopped: here(3) }))));
    await waitFor(() => expect(view.result.current.offer).toEqual({ interaction: here(2), stopped: here(30) }));
    // Still there when the Book is next opened without the server.
    expect(lastPlaces(manifest.id)).toEqual({ interaction: here(2), stopped: here(30) });
  });

  it('does not mix the queued place with a record this device has not seen', async () => {
    localStorage.setItem(`audiobook.pending.${manifest.id}`, JSON.stringify({ stopped: here(30) }));
    const { view } = setup((_, init) => {
      if (init?.method === 'PUT') throw new TypeError('offline');
      return json(200, stored(4, { interaction: here(2), stopped: here(3) }));
    });
    await waitFor(() => expect(view.result.current.offer).toEqual({ stopped: here(30) }));
  });

  it('sends the interaction a failed save could not, with the next save', async () => {
    let failing = true;
    const { view, f } = setup((_, init) => {
      if (init?.method !== 'PUT') return json(404, {});
      return failing ? json(502, { error: 'boom' }) : json(200, stored(1));
    });
    await waitFor(() => expect(f).toHaveBeenCalled());
    act(() => view.result.current.interact(20));
    await waitFor(() => expect(readPending(manifest.id)).not.toBeNull());
    failing = false;
    act(() => view.result.current.movedOn(0));
    await waitFor(() => expect(readPending(manifest.id)).toBeNull());
    expect(puts(f).at(-1)).toMatchObject({ interaction: { offset: 20 }, stopped: { offset: 0 } });
  });

  it('saves only the Stopped Place when the audio went on by itself', async () => {
    const { view, f } = setup((_, init) => (init?.method === 'PUT' ? json(200, stored(1)) : json(404, {})));
    await waitFor(() => expect(f).toHaveBeenCalled());
    act(() => view.result.current.movedOn(0));
    await waitFor(() => expect(puts(f)).toHaveLength(1));
    expect(puts(f)[0].stopped).toMatchObject({ chapterId: chapter.id, offset: 0 });
    expect(puts(f)[0].interaction).toBeUndefined();
  });

  it('takes the chosen place of another device and remembers both', async () => {
    const other = stored(9, { interaction: here(5), stopped: here(55) });
    const { view, f } = setup((_, init) => (init?.method === 'PUT' ? json(409, { error: 'x', current: other }) : json(404, {})));
    await waitFor(() => expect(f).toHaveBeenCalled());
    act(() => view.result.current.interact());
    await waitFor(() => expect(view.result.current.conflict).not.toBeNull());
    localStorage.removeItem(`audiobook.place.${manifest.id}`);
    let place: Place | null = null;
    act(() => { place = view.result.current.acceptOther(here(5)); });
    expect(place).toEqual(here(5));
    expect(lastPlaces(manifest.id)).toEqual({ interaction: here(5), stopped: here(55) });
  });

  it('ignores server failures', async () => {
    const { view, f } = setup((url, init) => (init?.method === 'PUT' ? json(500, { error: 'boom' }) : json(500, {})));
    await waitFor(() => expect(f).toHaveBeenCalled());
    act(() => view.result.current.interact());
    await waitFor(() => expect(puts(f)).toHaveLength(1));
    expect(view.result.current.conflict).toBeNull();
  });
});

describe('fade out', () => {
  it('lowers the volume, pauses and restores it', async () => {
    const { usePlayer } = await import('./usePlayer');
    class A extends EventTarget {
      src = '';
      currentTime = 0;
      playbackRate = 1;
      volume = 0.8;
      paused = false;
      play() { return Promise.resolve(); }
      pause() { this.paused = true; }
      removeAttribute() {}
      load() {}
    }
    const audio = new A();
    vi.stubGlobal('Audio', function () { return audio; });
    vi.stubGlobal('fetch', vi.fn(async () => new Response('x')));
    vi.useFakeTimers();
    const view = renderHook(() => usePlayer({ bookId: manifest.id, chapter, autoplay: false, onChapterEnd: () => {} }));
    audio.paused = false; // playing by now; loading had paused the element
    const done = vi.fn();
    let promise: Promise<void> = Promise.resolve();
    act(() => { promise = view.result.current.fadeOutAndPause(1000).then(done); });
    await act(async () => { await vi.advanceTimersByTimeAsync(500); });
    expect(audio.volume).toBeLessThan(0.8);
    expect(audio.paused).toBe(false);
    await act(async () => { await vi.advanceTimersByTimeAsync(600); });
    await promise;
    expect(done).toHaveBeenCalled();
    expect(audio.paused).toBe(true);
    expect(audio.volume).toBe(0.8);
  });
});

describe('fade out can be cancelled', () => {
  it('playing again during a fade keeps the audio going at full volume', async () => {
    const { usePlayer } = await import('./usePlayer');
    class A extends EventTarget {
      src = '';
      currentTime = 0;
      playbackRate = 1;
      volume = 0.8;
      paused = false;
      play() { this.paused = false; return Promise.resolve(); }
      pause() { this.paused = true; }
      removeAttribute() {}
      load() {}
    }
    const audio = new A();
    vi.stubGlobal('Audio', function () { return audio; });
    vi.stubGlobal('fetch', vi.fn(async () => new Response('x')));
    vi.useFakeTimers();
    const view = renderHook(() => usePlayer({ bookId: manifest.id, chapter, autoplay: false, onChapterEnd: () => {} }));
    let result: boolean | undefined;
    act(() => { void view.result.current.fadeOutAndPause(8000).then((r) => { result = r; }); });
    await act(async () => { await vi.advanceTimersByTimeAsync(4000); });
    expect(audio.volume).toBeLessThan(0.8);
    act(() => view.result.current.play());
    await act(async () => { await vi.advanceTimersByTimeAsync(10_000); });
    expect(result).toBe(false);
    expect(audio.volume).toBe(0.8);
    expect(audio.paused).toBe(false);
  });
});
