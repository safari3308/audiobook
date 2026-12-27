import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { PublishedManifest } from '../api/library';
import { clearLocalProgress } from './progress';
import { listSpots, noteSpot, readSpot, writeSpot } from './spot';

const spot = { title: 'Book', chapterCount: 1, durationSeconds: 10 };
const at = (chapterSeconds: number) => ({ chapterTitle: 'One', chapterNumber: 1, chapterSeconds, bookSeconds: chapterSeconds, chapterDurationSeconds: 10 });
const manifest = {
  id: 'b', title: 'Book', durationSeconds: 10,
  chapters: [{ id: 'c1', title: 'One', durationSeconds: 10, parts: [{ index: 1, durationSeconds: 10 }] }],
} as unknown as PublishedManifest;

describe('the places the device can show without a manifest', () => {
  beforeEach(() => {
    localStorage.clear();
    vi.useRealTimers();
  });

  it('notes nothing for a Book without places, and locates the ones it knows', () => {
    noteSpot(manifest);
    expect(readSpot('b')).toBeNull();
    localStorage.setItem('audiobook.place.b', JSON.stringify({ stopped: { chapterId: 'c1', part: 1, offset: 4 }, interaction: { chapterId: 'gone', part: 1, offset: 1 } }));
    noteSpot(manifest);
    expect(readSpot('b')).toMatchObject({ ...spot, stopped: at(4) });
    expect(readSpot('b')?.interaction).toBeUndefined();
  });

  it('lists the newest first, and looking again does not move a Book up', () => {
    writeSpot('old', { ...spot, stopped: at(1) }, 100);
    writeSpot('new', { ...spot, stopped: at(1) }, 200);
    writeSpot('old', { ...spot, stopped: at(1) });
    expect(listSpots().map((s) => s.bookId)).toEqual(['new', 'old']);
    writeSpot('old', { ...spot, stopped: at(2) });
    expect(listSpots().map((s) => s.bookId)).toEqual(['old', 'new']);
  });

  it('skips a broken entry and is forgotten with the places', () => {
    localStorage.setItem('audiobook.spot.x', '{broken');
    writeSpot('b', spot);
    expect(listSpots().map((s) => s.bookId)).toEqual(['b']);
    clearLocalProgress();
    expect(listSpots()).toEqual([]);
  });
});
