import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import type { SpellIssue } from '../api/spellcheck';
import { routeFetch } from '../test/helpers';
import { useSpellcheck } from './useSpellcheck';

const chapters = [
  { id: 'c1', title: 'Chapter 1' },
  { id: 'c2', title: 'Chapter 2' },
];

const mkIssue = (over: Partial<SpellIssue> = {}): SpellIssue => ({
  id: 'i1',
  chapterId: 'c1',
  paragraphIndex: 0,
  start: 0,
  end: 3,
  original: 'teh',
  suggestions: ['the'],
  source: 'offline',
  kind: 'spelling',
  ...over,
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('useSpellcheck', () => {
  it('scans the whole book, loads dictionaries, filters, ignores, and updates book/studio dictionaries', async () => {
    const onApplied = vi.fn();
    let bookWords = ['existing'];
    let studioWords = ['global'];
    let allowEnglish = true;
    const fetchMock = routeFetch({
      'POST /api/studio/books/b1/spellcheck': {
        bookId: 'b1',
        language: 'vi',
        allowEnglish: true,
        total: 2,
        chapters: [{ chapterId: 'c1', title: 'Chapter 1', count: 2 }],
        issues: [
          mkIssue({ id: 'i1', original: 'Gandalf', suggestions: [] }),
          mkIssue({ id: 'i2', original: 'teh', suggestions: ['the'], source: 'offline' }),
          mkIssue({ id: 'i3', original: 'bối', suggestions: ['tối'], source: 'llm' }),
        ],
      },
      'GET /api/studio/books/b1/dictionary': () => ({ allowEnglish, words: bookWords }),
      'POST /api/studio/books/b1/dictionary': (init?: RequestInit) => {
        const body = JSON.parse(String(init?.body)) as { word?: string; allowEnglish?: boolean };
        if (body.allowEnglish !== undefined) allowEnglish = body.allowEnglish;
        if (body.word) bookWords = [...bookWords, body.word.toLowerCase()];
        return { allowEnglish, words: bookWords };
      },
      'DELETE /api/studio/books/b1/dictionary?word=gandalf': () => {
        bookWords = bookWords.filter((w) => w !== 'gandalf');
        return { allowEnglish, words: bookWords };
      },
      'GET /api/studio/dictionary': () => ({ words: studioWords }),
      'POST /api/studio/dictionary': (init?: RequestInit) => {
        const body = JSON.parse(String(init?.body)) as { word: string };
        studioWords = [...studioWords, body.word.toLowerCase()];
        return { words: studioWords };
      },
      'DELETE /api/studio/dictionary?word=teh': () => {
        studioWords = studioWords.filter((w) => w !== 'teh');
        return { words: studioWords };
      },
      'POST /api/studio/books/b1/chapters/c1/spellcheck/apply-all': {
        chapter: { id: 'c1', title: 'Chapter 1', excluded: false, headingTitle: false, version: 'v2', paragraphs: [] },
        applied: 1,
      },
    });

    const { result } = renderHook(() =>
      useSpellcheck({ bookId: 'b1', language: 'vi', chapters, onApplied })
    );

    await act(async () => {
      await result.current.scanBook();
    });

    expect(result.current.summary?.total).toBe(2);
    expect(result.current.visibleIssues).toHaveLength(3);
    expect(result.current.groups[0].title).toBe('Chapter 1');

    act(() => result.current.setFilter('context'));
    expect(result.current.visibleIssues.map((i) => i.id)).toEqual(['i3']);
    act(() => result.current.setFilter('all'));

    act(() => result.current.ignoreIssue(result.current.issues[2]));
    expect(result.current.totalCount).toBe(2);

    await act(async () => {
      await result.current.addBookWord('Gandalf');
    });
    expect(result.current.bookWords).toContain('gandalf');
    expect(result.current.issues.map((i) => i.id)).toEqual(['i2', 'i3']);

    await act(async () => {
      await result.current.removeBookWord('gandalf');
    });
    expect(result.current.bookWords).not.toContain('gandalf');

    await act(async () => {
      await result.current.setAllowEnglish(false);
    });
    expect(result.current.allowEnglish).toBe(false);

    await act(async () => {
      await result.current.addStudioWord('teh');
    });
    expect(result.current.studioWords).toContain('teh');
    expect(result.current.issues.map((i) => i.id)).toEqual(['i3']);

    await act(async () => {
      await result.current.removeStudioWord('teh');
    });
    expect(result.current.studioWords).not.toContain('teh');

    // Re-add one fixable issue and apply-all on c1.
    act(() => result.current.setChapterIssues('c1', [mkIssue({ id: 'fix1' })]));
    await act(async () => {
      const applied = await result.current.applyChapterAll('c1', 'v1', result.current.issues);
      expect(applied?.applied).toBe(1);
    });
    expect(onApplied).toHaveBeenCalledTimes(1);
    expect(result.current.issues).toHaveLength(0);

    // Jump target nonce increments cleanly.
    act(() => result.current.requestJump(mkIssue({ id: 'j1', paragraphIndex: 2, start: 4, end: 8 })));
    expect(result.current.jumpTarget).toMatchObject({ chapterId: 'c1', paragraphIndex: 2, start: 4, end: 8, issueId: 'j1' });
    act(() => result.current.clearJumpTarget());
    expect(result.current.jumpTarget).toBeNull();

    expect(fetchMock).toHaveBeenCalled();
  });

  it('surfaces errors from scanBook and applyChapterAll', async () => {
    routeFetch({
      'POST /api/studio/books/b1/spellcheck': () =>
        new Response(JSON.stringify({ error: 'scan failed' }), { status: 500 }),
      'POST /api/studio/books/b1/chapters/c1/spellcheck/apply-all': () =>
        new Response(JSON.stringify({ error: 'chapter changed' }), { status: 409 }),
      'POST /api/studio/books/b1/dictionary': () =>
        new Response(JSON.stringify({ error: 'bad word' }), { status: 400 }),
      'POST /api/studio/dictionary': () =>
        new Response(JSON.stringify({ error: 'studio err' }), { status: 500 }),
    });

    const { result } = renderHook(() =>
      useSpellcheck({ bookId: 'b1', language: 'en', chapters })
    );

    await act(async () => {
      await result.current.scanBook();
    });
    expect(result.current.error).toBe('scan failed');

    await act(async () => {
      const res = await result.current.applyChapterAll('c1', 'v1', [mkIssue()]);
      expect(res).toBeNull();
    });
    expect(result.current.error).toBe('chapter changed');

    await act(async () => {
      await result.current.addBookWord('bad');
    });
    expect(result.current.error).toBe('bad word');

    await act(async () => {
      await result.current.addStudioWord('bad');
    });
    expect(result.current.error).toBe('studio err');

    // Empty replacements short-circuits without hitting the server.
    await act(async () => {
      const res = await result.current.applyChapterAll('c1', 'v1', [mkIssue({ suggestions: [] })]);
      expect(res).toBeNull();
    });
  });

  it('removes a single issue by ID and handles removeIssueById', () => {
    const { result } = renderHook(() =>
      useSpellcheck({ bookId: 'b1', language: 'en', chapters })
    );
    act(() => result.current.setChapterIssues('c1', [mkIssue({ id: 'a' }), mkIssue({ id: 'b' })]));
    act(() => result.current.removeIssueById('a'));
    expect(result.current.issues.map((i) => i.id)).toEqual(['b']);
  });

  it('keeps remaining issues with refreshed offsets on partial apply-all', async () => {
    routeFetch({
      'POST /api/studio/books/b1/chapters/c1/spellcheck/apply-all': {
        chapter: { id: 'c1', title: 'Chapter 1', excluded: false, headingTitle: false, version: 'v2', paragraphs: [] },
        applied: 1,
      },
      'POST /api/studio/books/b1/chapters/c1/spellcheck': {
        chapterId: 'c1',
        total: 1,
        issues: [mkIssue({ id: 'i2-new', start: 6, end: 11, original: 'trưòmg', suggestions: ['trường'] })],
      },
    });

    const { result } = renderHook(() =>
      useSpellcheck({ bookId: 'b1', language: 'vi', chapters })
    );
    act(() =>
      result.current.setChapterIssues('c1', [
        mkIssue({ id: 'i1', start: 0, end: 6, original: 'ngườii', suggestions: ['người'] }),
        mkIssue({ id: 'i2', start: 7, end: 13, original: 'trưòmg', suggestions: ['trường'] }),
      ])
    );

    await act(async () => {
      await result.current.applyChapterAll('c1', 'v1', [result.current.issues[0]], { partial: true });
    });

    expect(result.current.issues).toEqual([
      expect.objectContaining({ id: 'i2-new', start: 6, end: 11, original: 'trưòmg' }),
    ]);
  });

  it('falls back to removing only the applied ID if post-partial re-check fails', async () => {
    routeFetch({
      'POST /api/studio/books/b1/chapters/c1/spellcheck/apply-all': {
        chapter: { id: 'c1', title: 'Chapter 1', excluded: false, headingTitle: false, version: 'v2', paragraphs: [] },
        applied: 1,
      },
      'POST /api/studio/books/b1/chapters/c1/spellcheck': () =>
        new Response(JSON.stringify({ error: 'offline' }), { status: 503 }),
    });

    const { result } = renderHook(() =>
      useSpellcheck({ bookId: 'b1', language: 'vi', chapters })
    );
    act(() =>
      result.current.setChapterIssues('c1', [
        mkIssue({ id: 'i1', start: 0, end: 6, original: 'ngườii', suggestions: ['người'] }),
        mkIssue({ id: 'i2', start: 7, end: 13, original: 'trưòmg', suggestions: ['trường'] }),
      ])
    );

    await act(async () => {
      await result.current.applyChapterAll('c1', 'v1', [result.current.issues[0]], { partial: true });
    });

    expect(result.current.issues.map((i) => i.id)).toEqual(['i2']);
  });

  it('returns false from setAllowEnglish when the server fails', async () => {
    routeFetch({
      'POST /api/studio/books/b1/dictionary': () =>
        new Response(JSON.stringify({ error: 'db locked' }), { status: 500 }),
    });

    const { result } = renderHook(() =>
      useSpellcheck({ bookId: 'b1', language: 'vi', chapters })
    );
    await act(async () => {
      const ok = await result.current.setAllowEnglish(false);
      expect(ok).toBe(false);
    });
    expect(result.current.error).toBe('db locked');
  });

  it('re-checks and keeps unfixable issues after Accept all when some issues have no suggestion', async () => {
    routeFetch({
      'POST /api/studio/books/b1/chapters/c1/spellcheck/apply-all': {
        chapter: { id: 'c1', title: 'Chapter 1', excluded: false, headingTitle: false, version: 'v2', paragraphs: [] },
        applied: 1,
      },
      'POST /api/studio/books/b1/chapters/c1/spellcheck': {
        chapterId: 'c1',
        total: 1,
        issues: [mkIssue({ id: 'unfixable', start: 6, end: 12, original: 'xkzqwp', suggestions: [] })],
      },
    });

    const { result } = renderHook(() =>
      useSpellcheck({ bookId: 'b1', language: 'en', chapters })
    );
    act(() =>
      result.current.setChapterIssues('c1', [
        mkIssue({ id: 'fixable', start: 0, end: 3, original: 'teh', suggestions: ['the'] }),
        mkIssue({ id: 'unfixable', start: 4, end: 10, original: 'xkzqwp', suggestions: [] }),
      ])
    );

    await act(async () => {
      await result.current.applyChapterAll('c1', 'v1', result.current.issues);
    });

    expect(result.current.issues.map((i) => i.id)).toEqual(['unfixable']);
  });
});
