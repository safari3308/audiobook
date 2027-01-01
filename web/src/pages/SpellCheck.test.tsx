import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { OpenChapter } from '../api/books';
import type { SpellIssue } from '../api/spellcheck';
import { activateLocale } from '../i18n';
import { rememberFind } from '../lib/chapterSearch';
import { FAST_VIEW_MIN_PARAGRAPHS } from '../lib/fastView';
import { findEditor } from '../test/editor';
import { routeFetch } from '../test/helpers';
import { renderStudio } from '../test/studio';

const tts = {
  reachable: true,
  ffmpeg: true,
  voices: [{ id: 'v', name: 'v', gender: 'male', description: '', languages: ['vi'] }],
};

beforeEach(() => {
  activateLocale('en');
  localStorage.setItem('audiobook.studio.layout.b1', JSON.stringify({ panel: { height: 320, open: true, tab: 'spellcheck' } }));
  sessionStorage.clear();
  rememberFind('b1', { pattern: '', open: false });
  Element.prototype.scrollIntoView = vi.fn();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('Studio Spell Check integration', () => {
  it('decorates offline & llm issues in TipTap, preserves Formatting and Undo on single Accept, and supports Accept all', async () => {
    const base = '/api/studio/books/b1/chapters/c1';
    const chapter: OpenChapter = {
      id: 'c1',
      title: 'Chương 1',
      excluded: false,
      headingTitle: false,
      version: 'v1',
      paragraphs: [
        {
          kind: 'text',
          sentences: [{ id: 's1', text: 'Đây là sử lý và tối.', marks: [{ t: 'b', s: 7, e: 12 }] }],
        },
      ],
    };

    const issues: SpellIssue[] = [
      {
        id: 'i1',
        chapterId: 'c1',
        paragraphIndex: 0,
        start: 7,
        end: 12,
        original: 'sử lý',
        suggestions: ['xử lý'],
        reason: 'Confusion pair',
        source: 'offline',
        kind: 'confusion',
      },
      {
        id: 'i2',
        chapterId: 'c1',
        paragraphIndex: 0,
        start: 16,
        end: 19,
        original: 'tối',
        suggestions: ['tôi'],
        reason: 'Context check',
        source: 'llm',
        kind: 'confusion',
      },
    ];

    let applyAllBody: unknown = null;
    routeFetch({
      '/api/studio/tts?lang=vi': tts,
      '/api/studio/books/b1/narration': { job: null, chapters: [] },
      '/api/studio/books/b1': {
        id: 'b1',
        title: 'Sách thử',
        author: '',
        language: 'vi',
        voice: 'v',
        speed: 1,
        sourceFormat: 'txt',
        sourceFileName: 'a.txt',
        hasCover: false,
        chapterCount: 1,
        createdAt: '',
        updatedAt: '1',
        undoSplit: false,
        contributors: [],
        credits: '',
        chapters: [{ id: 'c1', title: 'Chương 1', excluded: false, paragraphCount: 1, characterCount: 20 }],
      },
      'POST /api/studio/books/b1/scan': { chapters: [], first: { id: '', heading: '' } },
      'GET /api/studio/books/b1/dictionary': { allowEnglish: true, words: [] },
      'GET /api/studio/dictionary': { words: [] },
      [base]: () => chapter,
      [`POST ${base}/spellcheck`]: () => ({ chapterId: 'c1', issues, total: issues.length }),
      'POST /api/studio/books/b1/spellcheck': () => ({
        bookId: 'b1',
        language: 'vi',
        allowEnglish: true,
        total: issues.length,
        chapters: [{ chapterId: 'c1', title: 'Chương 1', count: issues.length }],
        issues,
      }),
      [`PUT ${base}/text`]: () => chapter,
      [`POST ${base}/spellcheck/apply-all`]: (init?: RequestInit) => {
        applyAllBody = JSON.parse(String(init?.body));
        return {
          chapter: {
            ...chapter,
            version: 'v2',
            paragraphs: [{ kind: 'text', sentences: [{ id: 's1', text: 'Đây là xử lý và tôi.', marks: [{ t: 'b', s: 7, e: 12 }] }] }],
          },
          applied: 2,
        };
      },
    });

    renderStudio('/books/b1/chapters/c1');
    const editor = await findEditor();
    const dom = editor.view.dom;

    // Wait for live debounced chapter spell check to decorate TipTap spans.
    await waitFor(
      () => {
        const offline = dom.querySelector('.spell-issue-offline');
        const llm = dom.querySelector('.spell-issue-llm');
        expect(offline?.textContent).toBe('sử lý');
        expect(llm?.textContent).toBe('tối');
      },
      { timeout: 2500 }
    );

    // Click inline underlined span to open SpellIssuePopover.
    await userEvent.click(dom.querySelector('.spell-issue-offline')!);
    const dialog = await screen.findByRole('dialog', { name: 'Spell check suggestions' });
    expect(within(dialog).getByText('Confusion pair')).toBeTruthy();

    // Accept suggestion in-place: preserves bold mark and supports Undo.
    await userEvent.click(within(dialog).getByRole('button', { name: 'xử lý' }));
    await waitFor(() => expect(dom.querySelector('strong')?.textContent).toBe('xử lý'));

    // Undo restores original text and bold mark.
    await userEvent.keyboard('{Control>}z{/Control}');
    await waitFor(() => expect(dom.querySelector('strong')?.textContent).toBe('sử lý'));

    // Scan book from bottom panel and run Accept all.
    await userEvent.click(screen.getByRole('button', { name: 'Spell Check Book' }));
    await userEvent.click(await screen.findByRole('button', { name: 'Accept all (2)' }));
    await waitFor(() => {
      expect(applyAllBody).toEqual({
        base: 'v1',
        replacements: [
          { paragraphIndex: 0, start: 7, end: 12, original: 'sử lý', replacement: 'xử lý' },
          { paragraphIndex: 0, start: 16, end: 19, original: 'tối', replacement: 'tôi' },
        ],
      });
    });
  });

  it('jumps to and highlights an issue inside Fast View without mounting TipTap', async () => {
    const base = '/api/studio/books/b1/chapters/c-large';
    const paragraphs = Array.from({ length: FAST_VIEW_MIN_PARAGRAPHS + 5 }, (_, i) => ({
      kind: 'text' as const,
      sentences: [{ id: `s${i}`, text: i === 0 ? 'Có lỗi ngườii ở đây.' : `Đoạn bình thường số ${i}.` }],
    }));

    routeFetch({
      '/api/studio/tts?lang=vi': tts,
      '/api/studio/books/b1/narration': { job: null, chapters: [] },
      '/api/studio/books/b1': {
        id: 'b1',
        title: 'Sách lớn',
        author: '',
        language: 'vi',
        voice: 'v',
        speed: 1,
        sourceFormat: 'txt',
        sourceFileName: 'big.txt',
        hasCover: false,
        chapterCount: 1,
        createdAt: '',
        updatedAt: '1',
        undoSplit: false,
        contributors: [],
        credits: '',
        chapters: [{ id: 'c-large', title: 'Chương lớn', excluded: false, paragraphCount: paragraphs.length, characterCount: 12000 }],
      },
      'POST /api/studio/books/b1/scan': { chapters: [], first: { id: '', heading: '' } },
      'GET /api/studio/books/b1/dictionary': { allowEnglish: true, words: [] },
      'GET /api/studio/dictionary': { words: [] },
      [base]: {
        id: 'c-large',
        title: 'Chương lớn',
        excluded: false,
        headingTitle: false,
        version: 'v1',
        paragraphs,
      },
      'POST /api/studio/books/b1/spellcheck': {
        bookId: 'b1',
        language: 'vi',
        allowEnglish: true,
        total: 1,
        chapters: [{ chapterId: 'c-large', title: 'Chương lớn', count: 1 }],
        issues: [
          {
            id: 'fast-1',
            chapterId: 'c-large',
            paragraphIndex: 0,
            start: 7,
            end: 13,
            original: 'ngườii',
            suggestions: ['người'],
            source: 'offline',
            kind: 'syllable',
          },
        ],
      },
    });

    renderStudio('/books/b1/chapters/c-large');
    expect(await screen.findByTestId('fast-chapter-view')).toBeTruthy();
    expect(document.querySelector('[data-editor]')).toBeNull();

    await userEvent.click(screen.getByRole('button', { name: 'Spell Check Book' }));
    await userEvent.click(await screen.findByRole('button', { name: /^ngườii/ }));

    await waitFor(() => {
      const mark = document.querySelector('[data-spell-jump]');
      expect(mark?.textContent).toBe('ngườii');
    });
    expect(document.querySelector('[data-editor]')).toBeNull();
  });
});
