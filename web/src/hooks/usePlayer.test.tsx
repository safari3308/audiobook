import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import type { ChapterRef } from '../api/library';
import { needsFetchedAudio, rememberFetchedAudio } from '../lib/audioFallback';
import { listeningAudio } from '../lib/listeningAudio';
import { FakeAudio } from '../test/fakeAudio';
import { usePlayer } from './usePlayer';

const part = (index: number, durationSeconds: number) => ({ index, audio: `audio/p${index}.m4a`, timing: '', durationSeconds, size: 1, firstSentence: '', lastSentence: '' });
const one: ChapterRef = { id: 'c1', title: 'One', durationSeconds: 70, parts: [part(1, 40), part(2, 30)] };
const two: ChapterRef = { id: 'c2', title: 'Two', durationSeconds: 60, parts: [part(1, 60)] };

const refusal = (name: string) => Object.assign(new Error(name), { name });
const audioUrl = (chapter: ChapterRef) => (index: number) => `/${chapter.id}/${index}`;

beforeEach(() => {
  FakeAudio.instances = [];
  vi.stubGlobal('Audio', FakeAudio);
  vi.stubGlobal('caches', undefined);
});
afterEach(() => {
  FakeAudio.ios = false;
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

/** A player on the Listener's element, as one Chapter page holds it. */
async function mount(chapter: ChapterRef, autoplay = false) {
  const url = audioUrl(chapter);
  const view = renderHook(() => usePlayer({ bookId: 'b1', chapter, autoplay, onChapterEnd: () => {}, audioUrl: url, element: listeningAudio }));
  await waitFor(() => expect(view.result.current.loading).toBe(false));
  return view;
}

describe('usePlayer on a shared element', () => {
  it('plays the next Chapter on the same element, with nothing left of the last one', async () => {
    const first = await mount(one);
    act(() => first.result.current.setSpeed(1.5));
    act(() => first.result.current.play());
    act(() => FakeAudio.last.tick(12));
    const load = vi.spyOn(FakeAudio.prototype, 'load');
    first.unmount();
    expect(FakeAudio.last.paused).toBe(true);
    expect(FakeAudio.last.src).toBe('');
    expect(load).toHaveBeenCalled(); // empties the element and its queued events

    const next = await mount(two, true);
    await waitFor(() => expect(next.result.current.playing).toBe(true));
    expect(FakeAudio.instances).toHaveLength(1);
    expect(FakeAudio.last.src).toBe('/c2/1');
    expect(FakeAudio.last.playbackRate).toBe(1.5);
    expect(next.result.current.duration).toBe(60);
  });

  it('ignores events while its own source is not on the element', async () => {
    const url = audioUrl(two);
    const onChapterEnd = vi.fn();
    const view = renderHook(() => usePlayer({ bookId: 'b1', chapter: two, autoplay: false, onChapterEnd, audioUrl: url, element: listeningAudio }));
    // Late events of an earlier source, before this Chapter's own is there.
    act(() => {
      FakeAudio.last.tick(33);
      FakeAudio.last.dispatchEvent(new Event('play'));
      FakeAudio.last.dispatchEvent(new Event('playing'));
      FakeAudio.last.dispatchEvent(new Event('error'));
      FakeAudio.last.dispatchEvent(new Event('ended'));
      FakeAudio.last.dispatchEvent(new Event('pause'));
    });
    expect(view.result.current.time).toBe(0);
    expect(view.result.current.playing).toBe(false);
    expect(view.result.current.error).toBe('');
    expect(onChapterEnd).not.toHaveBeenCalled();
    await waitFor(() => expect(view.result.current.loading).toBe(false));
    expect(view.result.current.time).toBe(0);
  });

  it('keeps a player without a shared element to itself', async () => {
    const listener = await mount(one);
    const url = audioUrl(two); // a new function each render would reload for ever
    const studio = renderHook(() => usePlayer({ bookId: 'b1', chapter: two, autoplay: false, onChapterEnd: () => {}, audioUrl: url }));
    const other = renderHook(() => usePlayer({ bookId: 'b1', chapter: two, autoplay: false, onChapterEnd: () => {}, audioUrl: url }));
    await waitFor(() => expect(studio.result.current.loading || other.result.current.loading).toBe(false));
    expect(FakeAudio.instances).toHaveLength(3);
    act(() => listener.result.current.play());
    studio.unmount();
    other.unmount();
    expect(listeningAudio()).toBe(FakeAudio.instances[0]);
    expect(FakeAudio.instances[0].paused).toBe(false);
    expect(FakeAudio.instances[0].src).toBe('/c1/1');
  });
});

describe('usePlayer when play() is refused', () => {
  it('stays paused and ready, without an error, and one tap plays', async () => {
    vi.spyOn(FakeAudio.prototype, 'play').mockRejectedValueOnce(refusal('NotAllowedError'));
    const view = await mount(one, true);
    await act(async () => {});
    expect(view.result.current).toMatchObject({ playing: false, error: '', loading: false });
    expect(FakeAudio.last.src).toBe('/c1/1');
    act(() => view.result.current.play());
    expect(view.result.current).toMatchObject({ playing: true, error: '' });
  });

  it('shows the player as paused when the next Part may not start', async () => {
    const view = await mount(one);
    act(() => view.result.current.play());
    vi.spyOn(FakeAudio.prototype, 'play').mockRejectedValueOnce(refusal('NotAllowedError'));
    await act(async () => {
      FakeAudio.last.dispatchEvent(new Event('ended'));
    });
    await waitFor(() => expect(FakeAudio.last.src).toBe('/c1/2'));
    await waitFor(() => expect(view.result.current.playing).toBe(false));
    expect(view.result.current.error).toBe('');
  });

  it('says nothing about a start that a newer load or a pause cut short', async () => {
    const view = await mount(one);
    vi.spyOn(FakeAudio.prototype, 'play').mockRejectedValueOnce(refusal('AbortError'));
    await act(async () => view.result.current.play());
    expect(view.result.current.error).toBe('');
    vi.spyOn(FakeAudio.prototype, 'play').mockRejectedValueOnce(refusal('AbortError'));
    await act(async () => view.result.current.seek(5, true));
    expect(view.result.current.error).toBe('');
  });

  it('reports a real failure until audio plays', async () => {
    const view = await mount(one);
    vi.spyOn(FakeAudio.prototype, 'play').mockRejectedValueOnce(refusal('NotSupportedError'));
    await act(async () => view.result.current.play());
    expect(view.result.current.error).toBe('play');
    act(() => view.result.current.play());
    expect(view.result.current.error).toBe('');
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false); // no second fetch to try
    act(() => {
      FakeAudio.last.dispatchEvent(new Event('error'));
    });
    expect(view.result.current.error).toBe('play');
    await act(async () => view.result.current.play()); // loads the Part again
    await waitFor(() => expect(view.result.current.playing).toBe(true));
    expect(view.result.current).toMatchObject({ error: '', failure: null });
  });
});

describe('usePlayer unlock', () => {
  it('loads inside the tap for audio that starts only after a load', async () => {
    const view = await mount(one);
    const load = vi.spyOn(FakeAudio.prototype, 'load');
    act(() => view.result.current.seek(50, true)); // Part 2
    expect(load).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(FakeAudio.last.src).toBe('/c1/2'));
    await waitFor(() => expect(view.result.current.playing).toBe(true));
  });

  it('leaves a playing element alone', async () => {
    const view = await mount(one);
    act(() => view.result.current.play());
    const load = vi.spyOn(FakeAudio.prototype, 'load');
    act(() => view.result.current.unlock());
    expect(load).not.toHaveBeenCalled();
    expect(FakeAudio.last.src).toBe('/c1/1');
  });
});

/** The element gives up on its source, as after a load that failed. */
function breakSource(code = 4, message = 'no source at https://store.example/a?X-Amz-Signature=abc') {
  const audio = FakeAudio.last;
  audio.error = { code, message };
  act(() => {
    audio.dispatchEvent(new Event('error'));
  });
}

describe('usePlayer when the audio URL does not play', () => {
  let fetch: ReturnType<typeof vi.fn<(url: string, init?: RequestInit) => Promise<Response>>>;
  beforeEach(() => {
    let n = 0;
    URL.createObjectURL = vi.fn(() => `blob:${++n}`);
    URL.revokeObjectURL = vi.fn();
    fetch = vi.fn(async () => new Response('audio', { headers: { 'Content-Type': 'application/octet-stream' } }));
    vi.stubGlobal('fetch', fetch);
  });

  it('fetches the Part, plays it from a typed Blob at the same place, and remembers that', async () => {
    const view = await mount(one);
    act(() => view.result.current.play());
    act(() => FakeAudio.last.tick(12));
    breakSource();
    await waitFor(() => expect(FakeAudio.last.src).toBe('blob:1'));
    await waitFor(() => expect(view.result.current.playing).toBe(true));
    expect(FakeAudio.last.currentTime).toBe(12);
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(fetch.mock.calls[0][0]).toBe('/c1/1');
    expect(fetch.mock.calls[0][1]!.cache).toBe('no-store');
    expect((vi.mocked(URL.createObjectURL).mock.calls[0][0] as Blob).type).toBe('audio/mp4');
    expect(view.result.current.error).toBe('');

    act(() => {
      FakeAudio.last.error = null;
      FakeAudio.last.dispatchEvent(new Event('loadedmetadata'));
      FakeAudio.last.dispatchEvent(new Event('ended'));
    });
    // The next Part does not fail first, and the last Blob is let go.
    await waitFor(() => expect(FakeAudio.last.src).toBe('blob:2'));
    expect(fetch.mock.calls[1][0]).toBe('/c1/2');
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:1');
    view.unmount();
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:2');
    await mount(two);
    expect(FakeAudio.last.src).toBe('blob:3');
  });

  it('tries once, then says why, without a URL; a tap tries again', async () => {
    const view = await mount(one);
    breakSource();
    await waitFor(() => expect(FakeAudio.last.src).toBe('blob:1'));
    expect(view.result.current.playing).toBe(false);
    breakSource();
    expect(view.result.current).toMatchObject({ error: 'play', failure: { from: 'fallback', code: 4 } });
    expect(fetch).toHaveBeenCalledTimes(1);

    FakeAudio.last.error = null;
    act(() => view.result.current.play());
    await waitFor(() => expect(FakeAudio.last.src).toBe('/c1/1'));
    await waitFor(() => expect(view.result.current.playing).toBe(true));
    expect(view.result.current.failure).toBeNull();
    breakSource();
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2));
  });

  it('reports the status of a fetch that is refused', async () => {
    fetch.mockResolvedValue(new Response('', { status: 403 }));
    const view = await mount(one);
    breakSource();
    await waitFor(() => expect(view.result.current.failure).toMatchObject({ from: 'fallback', status: 403 }));
  });

  it('stays ready for one tap when the start is then refused', async () => {
    const view = await mount(one);
    act(() => view.result.current.play());
    vi.spyOn(FakeAudio.prototype, 'play').mockRejectedValueOnce(refusal('NotAllowedError'));
    breakSource();
    await waitFor(() => expect(FakeAudio.last.src).toBe('blob:1'));
    await waitFor(() => expect(view.result.current.playing).toBe(false));
    expect(view.result.current.error).toBe('');
  });

  it('leaves the rejection of a failed source to the error event', async () => {
    const view = await mount(one);
    FakeAudio.last.error = { code: 4, message: '' };
    vi.spyOn(FakeAudio.prototype, 'play').mockRejectedValueOnce(refusal('NotSupportedError'));
    await act(async () => view.result.current.play());
    expect(view.result.current.error).toBe('');
  });

  it.each([
    ['a load given up on purpose', 1, true],
    ['being offline', 2, false],
  ])('does not fetch for %s', async (_, code, online) => {
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(online);
    const view = await mount(one);
    breakSource(code);
    expect(view.result.current).toMatchObject({ error: 'play', failure: { from: 'network', code } });
    expect(fetch).not.toHaveBeenCalled();
  });

  it('gives up the fetch when the Chapter is left', async () => {
    let answer: (r: Response) => void = () => {};
    fetch.mockImplementation(() => new Promise<Response>((r) => { answer = r; }));
    const view = await mount(one);
    breakSource();
    await waitFor(() => expect(fetch).toHaveBeenCalled());
    view.unmount();
    expect(fetch.mock.calls[0][1]!.signal!.aborted).toBe(true);
    await act(async () => answer(new Response('late')));
    expect(URL.createObjectURL).not.toHaveBeenCalled();
    expect(FakeAudio.last.src).toBe('');
  });

  it('starts where a seek made while fetching asked', async () => {
    let answer: (r: Response) => void = () => {};
    fetch.mockImplementation(() => new Promise<Response>((r) => { answer = r; }));
    const view = await mount(one);
    breakSource();
    await waitFor(() => expect(fetch).toHaveBeenCalled());
    act(() => view.result.current.seek(20));
    await act(async () => answer(new Response('x')));
    await waitFor(() => expect(FakeAudio.last.currentTime).toBe(20));
  });
});

/** A fetch that stays open until it is answered. */
function held(fetch: ReturnType<typeof vi.fn<(url: string, init?: RequestInit) => Promise<Response>>>) {
  const pending: ((r: Response) => void)[] = [];
  fetch.mockImplementation(() => new Promise<Response>((resolve) => pending.push(resolve)));
  return { pending, answer: () => act(async () => pending.at(-1)!(new Response('audio'))) };
}

const long: ChapterRef = { id: 'c3', title: 'Long', durationSeconds: 700, parts: [part(1, 400), part(2, 300)] };

describe('usePlayer while a Part is away', () => {
  let fetch: ReturnType<typeof vi.fn<(url: string, init?: RequestInit) => Promise<Response>>>;
  beforeEach(() => {
    let n = 0;
    URL.createObjectURL = vi.fn(() => `blob:${++n}`);
    URL.revokeObjectURL = vi.fn();
    fetch = vi.fn(async () => new Response('audio'));
    vi.stubGlobal('fetch', fetch);
  });

  it('keeps the last seek made before the data', async () => {
    FakeAudio.ios = true;
    const view = await mount(long);
    act(() => view.result.current.seek(450));
    await waitFor(() => expect(FakeAudio.last.src).toBe('/c3/2'));
    await waitFor(() => expect(view.result.current.loading).toBe(false));
    act(() => view.result.current.seek(500));
    act(() => view.result.current.seek(600));
    act(() => {
      FakeAudio.last.dispatchEvent(new Event('timeupdate')); // the element still says 0
      FakeAudio.last.dispatchEvent(new Event('loadedmetadata'));
    });
    expect(FakeAudio.last.currentTime).toBe(0);
    expect(view.result.current.time).toBe(600);
    act(() => view.result.current.play());
    await act(async () => FakeAudio.last.receive());
    expect(FakeAudio.last).toMatchObject({ currentTime: 200, seeking: false, muted: false });
    expect(view.result.current.time).toBe(600);
  });

  it.each([
    ['a dropped connection', 2, ''],
    ['an expired sign-in on a typed store', 4, 'audio/mp4'],
  ])('does not take %s for a missing type', async (_, code, type) => {
    fetch.mockImplementation(async () => new Response('audio', { headers: { 'Content-Type': type } }));
    const view = await mount(one);
    act(() => view.result.current.play());
    breakSource(code);
    await waitFor(() => expect(FakeAudio.last.src).toBe('blob:1'));
    act(() => {
      FakeAudio.last.error = null;
      FakeAudio.last.dispatchEvent(new Event('loadedmetadata'));
    });
    expect(needsFetchedAudio()).toBe(false);
    // The next hiccup of the same Part gets its own second try.
    act(() => view.result.current.seek(50));
    await waitFor(() => expect(FakeAudio.last.src).toBe('/c1/2'));
    act(() => view.result.current.seek(5));
    await waitFor(() => expect(FakeAudio.last.src).toBe('/c1/1'));
    breakSource(code);
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2));
  });

  it('silences the old Part and keeps its URL until the new one is there', async () => {
    rememberFetchedAudio();
    const view = await mount(one);
    act(() => view.result.current.play());
    const fetching = held(fetch);
    act(() => view.result.current.seek(50));
    await waitFor(() => expect(fetching.pending).toHaveLength(1));
    expect(FakeAudio.last.paused).toBe(true);
    expect(URL.revokeObjectURL).not.toHaveBeenCalled();
    expect(view.result.current).toMatchObject({ playing: true, loading: true, time: 50 });
    await fetching.answer();
    expect(FakeAudio.last).toMatchObject({ src: 'blob:2', paused: false, currentTime: 10 });
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:1');
  });

  it('takes a tap and a skip for the Part on its way, without playing an empty element', async () => {
    rememberFetchedAudio();
    const view = await mount(long);
    const fetching = held(fetch);
    act(() => view.result.current.seek(450));
    await waitFor(() => expect(fetching.pending).toHaveLength(1));
    const play = vi.spyOn(FakeAudio.prototype, 'play');
    const load = vi.spyOn(FakeAudio.prototype, 'load');
    act(() => view.result.current.seek(460, true));
    expect(load).toHaveBeenCalled(); // inside the tap, for iOS
    act(() => view.result.current.skip(30));
    expect(view.result.current.time).toBe(490);
    expect(play).not.toHaveBeenCalled();
    await fetching.answer();
    expect(play).toHaveBeenCalledTimes(1);
    expect(FakeAudio.last).toMatchObject({ src: 'blob:2', currentTime: 90 });
    expect(fetching.pending).toHaveLength(1);
  });

  it('keeps the next Part through pause and play, and stays paused after a last pause', async () => {
    rememberFetchedAudio();
    const view = await mount(long);
    act(() => view.result.current.play());
    const fetching = held(fetch);
    FakeAudio.last.ended = true;
    act(() => {
      FakeAudio.last.dispatchEvent(new Event('ended'));
    });
    await waitFor(() => expect(fetching.pending).toHaveLength(1));
    act(() => view.result.current.pause());
    act(() => view.result.current.play());
    act(() => view.result.current.pause());
    FakeAudio.last.ended = false;
    await fetching.answer();
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(fetch.mock.lastCall![0]).toBe('/c3/2');
    expect(FakeAudio.last.paused).toBe(true);
    expect(view.result.current.playing).toBe(false);
  });

  it.each([
    ['a Sentence tap', (p: ReturnType<typeof usePlayer>) => p.seek(30, true), 30, true],
    ['a skip back', (p: ReturnType<typeof usePlayer>) => p.skip(-15), 285, false],
  ])('loads the Part again for %s after a failure', async (_, act_, time, playing) => {
    fetch.mockRejectedValue(new TypeError('Load failed'));
    const view = await mount(long);
    act(() => view.result.current.play());
    act(() => FakeAudio.last.tick(300));
    breakSource(2);
    await waitFor(() => expect(view.result.current.error).toBe('play'));
    expect(view.result.current.failure).toMatchObject({ from: 'fallback', firstCode: 2 });
    FakeAudio.last.error = null;
    FakeAudio.last.currentTime = 0;
    act(() => act_(view.result.current));
    expect(view.result.current.time).toBe(time);
    await waitFor(() => expect(FakeAudio.last.src).toBe('/c3/1'));
    expect(FakeAudio.last.currentTime).toBe(time);
    await waitFor(() => expect(view.result.current.playing).toBe(playing));
  });

  it('loads the Part of a chosen place first', async () => {
    const view = renderHook(() => usePlayer({ bookId: 'b1', chapter: long, autoplay: false, onChapterEnd: () => {}, startAt: 450 }));
    await waitFor(() => expect(view.result.current.loading).toBe(false));
    expect(FakeAudio.last.src).toContain('audio/p2.m4a');
    expect(FakeAudio.last.currentTime).toBe(50);
  });
});

describe('usePlayer on iOS, before the first play', () => {
  beforeEach(() => {
    FakeAudio.ios = true;
  });

  it('gives a tapped place only once the data is there, muted until the seek ends', async () => {
    const view = await mount(one);
    act(() => view.result.current.seek(12, true));
    const audio = FakeAudio.last;
    expect(audio).toMatchObject({ currentTime: 0, paused: false, muted: true, readyState: 1 });
    act(() => {
      audio.dispatchEvent(new Event('timeupdate'));
      audio.dispatchEvent(new Event('loadedmetadata'));
    });
    expect(audio.currentTime).toBe(0);
    expect(view.result.current).toMatchObject({ playing: true, time: 12 });
    expect(view.result.current.position()).toBe(12);
    act(() => audio.receive());
    expect(audio).toMatchObject({ currentTime: 12, muted: true, seeking: true });
    await act(async () => {});
    expect(audio).toMatchObject({ muted: false, seeking: false });
    expect(view.result.current.position()).toBe(12);
    act(() => audio.tick(13));
    expect(view.result.current.time).toBe(13);
  });

  it('does the same for the place it was asked to start at', async () => {
    const url = audioUrl(long);
    const view = renderHook(() => usePlayer({ bookId: 'b1', chapter: long, autoplay: false, onChapterEnd: () => {}, audioUrl: url, startAt: 450 }));
    await waitFor(() => expect(view.result.current.loading).toBe(false));
    expect(FakeAudio.last).toMatchObject({ src: '/c3/2', currentTime: 0, muted: false });
    expect(view.result.current.time).toBe(450);
    expect(view.result.current.position()).toBe(450);
    act(() => view.result.current.play());
    expect(FakeAudio.last.muted).toBe(true);
    await act(async () => FakeAudio.last.receive());
    expect(FakeAudio.last).toMatchObject({ currentTime: 50, muted: false });
  });

  it('counts a slider move and a skip before the first Play', async () => {
    const view = await mount(one);
    act(() => view.result.current.seek(20));
    act(() => view.result.current.skip(5));
    expect(view.result.current.position()).toBe(25);
    expect(FakeAudio.last).toMatchObject({ currentTime: 0, muted: false });
    act(() => view.result.current.play());
    expect(FakeAudio.last.muted).toBe(true);
    await act(async () => FakeAudio.last.receive());
    expect(FakeAudio.last).toMatchObject({ currentTime: 25, muted: false });
  });

  it('keeps the place through a change of Part', async () => {
    const view = await mount(one);
    act(() => view.result.current.seek(50, true));
    await waitFor(() => expect(FakeAudio.last.muted).toBe(true));
    expect(FakeAudio.last).toMatchObject({ src: '/c1/2', currentTime: 0 });
    expect(view.result.current.position()).toBe(50);
    await act(async () => FakeAudio.last.receive());
    expect(FakeAudio.last).toMatchObject({ currentTime: 10, muted: false });
  });

  it('keeps the place when the Part has to be fetched', async () => {
    URL.createObjectURL = vi.fn(() => 'blob:1');
    URL.revokeObjectURL = vi.fn();
    vi.stubGlobal('fetch', vi.fn(async () => new Response('audio')));
    const view = await mount(one);
    act(() => view.result.current.seek(12, true));
    breakSource();
    await waitFor(() => expect(FakeAudio.last.src).toBe('blob:1'));
    await waitFor(() => expect(FakeAudio.last.muted).toBe(true));
    expect(FakeAudio.last.currentTime).toBe(0);
    expect(view.result.current.position()).toBe(12);
    await act(async () => FakeAudio.last.receive());
    expect(FakeAudio.last).toMatchObject({ currentTime: 12, muted: false });
  });

  it('never mutes a start at the beginning', async () => {
    const view = await mount(one);
    act(() => view.result.current.play());
    expect(FakeAudio.last.muted).toBe(false);
    await act(async () => FakeAudio.last.receive());
    expect(FakeAudio.last).toMatchObject({ currentTime: 0, muted: false });
  });

  it('mutes for a place tapped while the start from the beginning is still waiting', async () => {
    const view = await mount(one);
    act(() => view.result.current.play());
    act(() => view.result.current.seek(12));
    act(() => FakeAudio.last.receive());
    expect(FakeAudio.last).toMatchObject({ currentTime: 12, muted: true });
    await act(async () => {});
    expect(FakeAudio.last.muted).toBe(false);
  });

  it('unmutes on pause, and mutes again for the next Play', async () => {
    const view = await mount(one);
    act(() => view.result.current.seek(12, true));
    act(() => view.result.current.pause());
    expect(FakeAudio.last.muted).toBe(false);
    act(() => view.result.current.play());
    expect(FakeAudio.last.muted).toBe(true);
    await act(async () => FakeAudio.last.receive());
    expect(FakeAudio.last).toMatchObject({ currentTime: 12, muted: false });
  });

  it('leaves the element unmuted when the start is refused', async () => {
    const view = await mount(one);
    vi.spyOn(FakeAudio.prototype, 'play').mockRejectedValueOnce(refusal('NotAllowedError'));
    await act(async () => view.result.current.seek(12, true));
    expect(view.result.current.playing).toBe(false);
    expect(FakeAudio.last.muted).toBe(false);
    expect(view.result.current.position()).toBe(12);
  });

  it('leaves the shared element unmuted when the Chapter is left', async () => {
    const view = await mount(one);
    act(() => view.result.current.seek(12, true));
    expect(FakeAudio.last.muted).toBe(true);
    view.unmount();
    expect(FakeAudio.last.muted).toBe(false);
  });

  it('leaves the element unmuted after a fade and after a failure', async () => {
    const view = await mount(one);
    act(() => view.result.current.seek(12, true));
    await act(async () => {
      await view.result.current.fadeOutAndPause(0);
    });
    expect(FakeAudio.last.muted).toBe(false);
    act(() => view.result.current.play());
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false);
    breakSource(2);
    expect(view.result.current.error).toBe('play');
    expect(FakeAudio.last.muted).toBe(false);
  });
});
