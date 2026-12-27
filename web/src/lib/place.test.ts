import { describe, expect, it } from 'vitest';
import type { PublishedManifest } from '../api/library';
import type { Place } from '../api/progress';
import { countingPlace, locatePlace } from './place';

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
