import { describe, expect, it, vi } from 'vitest';
import { act, render, renderHook } from '@testing-library/react';
import type { ChapterRef, PublishedManifest } from '../api/library';
import {
  endListening,
  listeningState,
  onLeaveListening,
  openListening,
  publishListening,
  setFollowing,
  type SessionView,
} from '../lib/listeningSession';
import { useChapterSessionOf, useListening } from './useListeningSession';

const chapter = (id: string): ChapterRef => ({ id, title: id, durationSeconds: 10, parts: [] });
const manifest = { id: 'b1', chapters: [chapter('c1'), chapter('c2')] } as unknown as PublishedManifest;
const request = (id: string) => ({ manifest, chapter: chapter(id), arrived: null });
const view = (patch: Partial<SessionView> = {}) => ({ bookId: 'b1', chapterId: 'c1', playing: false, time: 0, ...patch }) as SessionView;
const serial = () => listeningState().session!.serial;

describe('the Listening Session store', () => {
  it('redraws only the readers of what changed', () => {
    const renders = { time: 0, playing: 0 };
    function Time() {
      renders.time++;
      const useSession = useChapterSessionOf('b1', 'c1');
      return <span>{useSession((v) => v.time, -1)}</span>;
    }
    function Playing() {
      renders.playing++;
      return <span>{String(useListening((s) => s.view?.playing))}</span>;
    }
    const screen = render(
      <>
        <Time />
        <Playing />
      </>
    );
    act(() => void openListening(request('c1')));
    act(() => publishListening(serial(), view()));
    const before = { ...renders };
    act(() => publishListening(serial(), view({ time: 1 })));
    expect(screen.container.textContent).toBe('1false');
    expect(renders).toEqual({ time: before.time + 1, playing: before.playing });
    // Nothing new: nobody hears of it.
    act(() => publishListening(serial(), view({ time: 1 })));
    expect(renders.time).toBe(before.time + 1);
  });

  it('answers the fallback while the session is on another Chapter', () => {
    const hook = renderHook(() => useChapterSessionOf('b1', 'c2')((v) => v.time, -1));
    act(() => void openListening(request('c1')));
    act(() => publishListening(serial(), view({ time: 4 })));
    expect(hook.result.current).toBe(-1);
  });

  it('keeps the session of the same Chapter and saves the place before switching', () => {
    openListening(request('c1'));
    const first = serial();
    const leave = vi.fn(() => expect(listeningState().session?.chapter.id).toBe('c1'));
    onLeaveListening(first, leave);
    openListening(request('c1'));
    expect(serial()).toBe(first);
    expect(leave).not.toHaveBeenCalled();

    setFollowing(false);
    publishListening(first, view());
    openListening(request('c2'));
    expect(leave).toHaveBeenCalledTimes(1);
    expect(listeningState()).toMatchObject({ view: null, following: true });
    // The old runner is late: nothing of it gets in.
    publishListening(first, view({ time: 9 }));
    onLeaveListening(first, leave)();
    endListening();
    endListening();
    expect(leave).toHaveBeenCalledTimes(1);
    expect(listeningState().session).toBeNull();
  });

  it('ends when the last page lets go, and not when one takes hold again at once', async () => {
    const leave = vi.fn();
    const release = openListening(request('c1'));
    const off = onLeaveListening(serial(), leave);
    release();
    const again = openListening(request('c1'));
    await Promise.resolve();
    expect(leave).not.toHaveBeenCalled();
    again();
    await Promise.resolve();
    expect(leave).toHaveBeenCalledTimes(1);
    expect(listeningState().session).toBeNull();
    off();
  });
});
