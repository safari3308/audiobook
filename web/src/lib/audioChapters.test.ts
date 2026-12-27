import { describe, expect, it } from 'vitest';
import type { ChapterRef } from '../api/library';
import { afterChapter, audioSummary, firstAudio, nextAudio, previousAudio } from './audioChapters';

/** One letter per Chapter: a has audio, l comes later, n is Text only. */
const book = (kinds: string): ChapterRef[] =>
  [...kinds].map((k, i) => ({
    id: `c${i + 1}`,
    title: `${i + 1}`,
    durationSeconds: k === 'a' ? 60 : 0,
    parts: k === 'a' ? [{ index: 1, audio: '', timing: '', durationSeconds: 60, size: 1, firstSentence: '', lastSentence: '' }] : [],
    ...(k === 'a' ? {} : { noAudio: k === 'l' ? ('later' as const) : ('never' as const) }),
  }));

const after = (kinds: string, id: string) => {
  const next = afterChapter(book(kinds), id);
  return next.kind === 'play' ? next.chapter.id : next.kind;
};

describe('afterChapter', () => {
  it('passes over Text only Chapters', () => {
    expect(after('ana', 'c1')).toBe('c3');
    expect(after('anna', 'c1')).toBe('c4');
  });

  it('stops where audio comes later, also behind a Text only Chapter', () => {
    expect(after('ala', 'c1')).toBe('later');
    expect(after('alla', 'c1')).toBe('later');
    expect(after('anla', 'c1')).toBe('later');
    expect(after('al', 'c1')).toBe('later');
  });

  it('ends after the last Chapter and after trailing Text only ones', () => {
    expect(after('aa', 'c2')).toBe('end');
    expect(after('ann', 'c1')).toBe('end');
    expect(after('a', 'gone')).toBe('end');
  });
});

describe('previous and next', () => {
  it('go to the nearest Chapter with audio, past both kinds', () => {
    const chapters = book('nalnan');
    expect(firstAudio(chapters)?.id).toBe('c2');
    expect(nextAudio(chapters, 'c2')?.id).toBe('c5');
    expect(previousAudio(chapters, 'c5')?.id).toBe('c2');
    expect(nextAudio(chapters, 'c3')?.id).toBe('c5');
    expect(previousAudio(chapters, 'c2')).toBeUndefined();
    expect(nextAudio(chapters, 'c5')).toBeUndefined();
    expect(previousAudio(chapters, 'gone')).toBeUndefined();
    expect(nextAudio(chapters, 'gone')).toBeUndefined();
  });

  it('find nothing without audio at all', () => {
    const chapters = book('lnl');
    expect(firstAudio(chapters)).toBeUndefined();
    expect(after('lnl', 'c1')).toBe('later');
    expect(audioSummary(chapters)).toEqual({ lastAudioChapterNumber: 0, audioLater: true, endsForNow: true, withAudio: 0, planned: 2 });
  });
});

describe('audioSummary', () => {
  it('counts Text only Chapters in neither number', () => {
    expect(audioSummary(book('aanl'))).toEqual({ lastAudioChapterNumber: 2, audioLater: true, endsForNow: true, withAudio: 2, planned: 3 });
    expect(audioSummary(book('an'))).toEqual({ lastAudioChapterNumber: 1, audioLater: false, endsForNow: false, withAudio: 1, planned: 1 });
  });
});
