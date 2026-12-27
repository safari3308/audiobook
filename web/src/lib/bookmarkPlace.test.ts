import { describe, expect, it } from 'vitest';
import type { Bookmark } from '../api/bookmarks';
import type { PublishedManifest } from '../api/library';
import { orderBookmarks, sentenceFinder, sentenceIds } from './bookmarkPlace';

const ids = ['aaaa-0', 'bbbb-1', 'cccc-2', 'bbbb-3', 'dddd-4'];
const find = sentenceFinder(ids);

describe('where a Bookmark opens after a republish', () => {
  it('is the Sentence with its id', () => {
    expect(find({ sentenceId: 'bbbb-3', sentenceIndex: 0 })).toBe('bbbb-3');
  });

  it('else the nearest Sentence with the same words', () => {
    // Text was added before it, so its id ends in another position.
    expect(find({ sentenceId: 'cccc-0', sentenceIndex: 0 })).toBe('cccc-2');
    expect(find({ sentenceId: 'bbbb-2', sentenceIndex: 4 })).toBe('bbbb-3');
    expect(find({ sentenceId: 'bbbb-9', sentenceIndex: 0 })).toBe('bbbb-1');
    // Between two, the earlier one.
    expect(find({ sentenceId: 'bbbb-9', sentenceIndex: 2 })).toBe('bbbb-1');
  });

  it('else the Sentence at its position, and never past the end', () => {
    expect(find({ sentenceId: 'eeee-2', sentenceIndex: 2 })).toBe('cccc-2');
    expect(find({ sentenceId: 'eeee-90', sentenceIndex: 90 })).toBe('dddd-4');
  });

  it('is nowhere in a Chapter without Sentences', () => {
    expect(sentenceFinder([])({ sentenceId: 'aaaa-0', sentenceIndex: 0 })).toBeNull();
  });

  it('counts Sentences in the order of the text', () => {
    expect(
      sentenceIds({ id: 'c', paragraphs: [{ kind: 'text', sentences: [{ id: 'a', text: 'A.' }] }, { kind: 'break', sentences: [] }, { kind: 'quote', sentences: [{ id: 'b', text: 'B.' }] }] })
    ).toEqual(['a', 'b']);
  });
});

it('lists Bookmarks in the order of the Book, with those of a Chapter that is gone last', () => {
  const manifest = { chapters: [{ id: 'c1' }, { id: 'c2' }] } as unknown as PublishedManifest;
  const mark = (chapterId: string, sentenceIndex: number, start: number, createdAt = '2026-01-01T00:00:00Z'): Bookmark => ({
    chapterId,
    sentenceId: `x-${sentenceIndex}`,
    sentenceIndex,
    start,
    text: 'words',
    createdAt,
  });
  const listed = orderBookmarks(manifest, [
    mark('gone', 0, 0, '2026-03-01T00:00:00Z'),
    mark('c2', 0, 0),
    mark('c1', 5, 0),
    mark('gone', 9, 0, '2026-02-01T00:00:00Z'),
    mark('c1', 2, 7),
    mark('c1', 2, 1),
  ]);
  expect(listed.map((p) => [p.chapter?.id ?? null, p.bookmark.sentenceIndex, p.bookmark.start])).toEqual([
    ['c1', 2, 1],
    ['c1', 2, 7],
    ['c1', 5, 0],
    ['c2', 0, 0],
    [null, 9, 0],
    [null, 0, 0],
  ]);
});

it('keeps Bookmarks of one place in the order they were made, whatever the form of the time', () => {
  const manifest = { chapters: [{ id: 'c1' }] } as unknown as PublishedManifest;
  const mark = (text: string, createdAt: string): Bookmark => ({ chapterId: 'c1', sentenceId: 'x-1', sentenceIndex: 1, start: 0, text, createdAt });
  const listed = orderBookmarks(manifest, [
    mark('later', '2026-01-01T00:00:00.5Z'),
    mark('b', '2026-01-01T00:00:00Z'),
    mark('a', '2026-01-01T00:00:00Z'),
  ]);
  expect(listed.map((p) => p.bookmark.text)).toEqual(['a', 'b', 'later']);
});
