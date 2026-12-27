import { describe, expect, it } from 'vitest';
import type { PublishedManifest } from '../api/library';
import type { Place } from '../api/progress';
import { atChapterEnd, bookShare, counting, countingPlace, listenAction, locatePlace, locateTime, lostAudio } from './place';

const part = (index: number, durationSeconds: number) => ({ index, audio: '', timing: '', durationSeconds, size: 1, firstSentence: '', lastSentence: '' });
const manifest = {
  id: 'b', title: 'Book', author: 'A', language: 'en', voice: 'v', publishedAt: '', durationSeconds: 2100,
  chapters: [
    { id: 'c1', title: 'One', durationSeconds: 900, parts: [part(1, 500), part(2, 400)] },
    { id: 'c2', title: 'Two', durationSeconds: 1200, parts: [part(1, 1200)] },
  ],
} as PublishedManifest;
const at = (chapterId: string, offset: number, partIndex = 1): Place => ({ chapterId, part: partIndex, offset, sentenceIndex: 0 });

describe('locatePlace', () => {
  it('says which Chapter, how far into it and into the Book', () => {
    expect(locatePlace(manifest, at('c2', 30))).toEqual({
      chapterTitle: 'Two', chapterNumber: 2, chapterSeconds: 30, bookSeconds: 930, chapterDurationSeconds: 1200,
    });
    expect(locatePlace(manifest, at('c1', 10, 2))).toMatchObject({ chapterNumber: 1, chapterSeconds: 510, bookSeconds: 510 });
  });

  it('clamps the offset to the Part, and takes the first Part for one that is gone', () => {
    expect(locatePlace(manifest, at('c1', 9999, 1))?.chapterSeconds).toBe(500);
    expect(locatePlace(manifest, at('c1', -5, 2))?.chapterSeconds).toBe(500);
    expect(locatePlace(manifest, at('c1', 20, 9))?.chapterSeconds).toBe(20);
  });

  it('knows nothing of a Chapter that is gone', () => {
    expect(locatePlace(manifest, at('zz', 1))).toBeNull();
  });
});

describe('countingPlace', () => {
  it('takes the Stopped Place when both are close, across Chapters too', () => {
    const stopped = at('c2', 100);
    expect(countingPlace(manifest, { stopped, interaction: at('c1', 350, 2) })).toMatchObject({ place: stopped, ask: false });
  });

  it('takes the Stopped Place at exactly 10 minutes, in either order', () => {
    const early = at('c1', 300.1);
    const late = at('c2', 0.1); // 900.1
    expect(countingPlace(manifest, { stopped: late, interaction: early })).toMatchObject({ place: late, ask: false });
    expect(countingPlace(manifest, { stopped: early, interaction: late })).toMatchObject({ place: early, ask: false });
  });

  it('asks when they are further apart, and shows the Last Interaction Place', () => {
    const interaction = at('c1', 300);
    expect(countingPlace(manifest, { stopped: at('c2', 0.1), interaction })).toMatchObject({ place: interaction, ask: true });
  });

  it('takes the one that is known, or whose Chapter is left', () => {
    const one = at('c1', 5);
    expect(countingPlace(manifest, { stopped: one })).toMatchObject({ place: one, ask: false });
    expect(countingPlace(manifest, { interaction: one })).toMatchObject({ place: one, ask: false });
    expect(countingPlace(manifest, { stopped: at('zz', 1), interaction: one })).toMatchObject({ place: one, ask: false });
    expect(countingPlace(manifest, { stopped: one, interaction: at('zz', 1) })).toMatchObject({ place: one, ask: false });
    expect(countingPlace(manifest, { stopped: at('zz', 1) })).toBeNull();
    expect(countingPlace(manifest, {})).toBeNull();
  });
});

describe('listenAction', () => {
  const where = (chapterNumber: number, chapterSeconds: number) => ({
    chapterTitle: '', chapterNumber, chapterSeconds, bookSeconds: 0, chapterDurationSeconds: 100,
  });

  it.each([
    ['no place', null, 'start'],
    ['a place', { at: where(1, 40), ask: false }, 'continue'],
    ['the end of an earlier Chapter', { at: where(1, 100), ask: false }, 'continue'],
    ['5 seconds before the end of the last', { at: where(2, 95), ask: false }, 'again'],
    ['more than that', { at: where(2, 94.8), ask: false }, 'continue'],
    ['the end, with something to ask', { at: where(2, 100), ask: true }, 'continue'],
  ])('%s', (_, counts, action) => {
    expect(listenAction(counts, 2)).toBe(action);
  });
});

describe('a time in a Chapter and the share of the Book', () => {
  it('knows where a time is, and nothing of a Chapter that is gone', () => {
    expect(locateTime(manifest, 'c2', 10)).toMatchObject({ chapterNumber: 2, bookSeconds: 910 });
    expect(locateTime(manifest, 'zz', 10)).toBeNull();
    expect(counting(null, undefined)).toBeNull();
  });

  it('is rounded down, and never outside 0 to 100', () => {
    expect(bookShare(159, 1000)).toBe(15);
    expect(bookShare(0.1 + 0.2, 0.3)).toBe(100);
    expect(bookShare(5000, 1000)).toBe(100);
    expect(bookShare(1, 0)).toBe(0);
  });
});

describe('listenAction while audio is missing', () => {
  const at = (chapterNumber: number, chapterSeconds: number, chapterDurationSeconds = 100) => ({
    chapterTitle: '', chapterNumber, chapterSeconds, bookSeconds: 0, chapterDurationSeconds,
  });

  it('ends the Book at the last Chapter with audio', () => {
    expect(listenAction({ at: at(2, 99), ask: false }, 2)).toBe('again');
    expect(listenAction({ at: at(1, 99), ask: false }, 2)).toBe('continue');
    expect(listenAction({ at: at(3, 0, 0), ask: false }, 2)).toBe('continue');
    expect(listenAction(null, 2)).toBe('start');
  });

  it('has no button without audio', () => {
    expect(listenAction(null, 0)).toBeNull();
    expect(listenAction({ at: at(1, 0, 0), ask: false }, 0)).toBeNull();
  });

  it('tells the end of a Chapter and a Chapter that lost its audio', () => {
    expect(atChapterEnd(at(1, 99.5))).toBe(true);
    expect(atChapterEnd(at(1, 99))).toBe(false);
    expect(atChapterEnd(at(1, 0, 0))).toBe(false);
    expect(lostAudio(at(1, 0, 0))).toBe(true);
    expect(lostAudio(at(1, 0))).toBe(false);
  });
});
