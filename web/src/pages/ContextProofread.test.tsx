import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { OpenChapter } from '../api/books';
import type { SpellIssue } from '../api/spellcheck';
import { activateLocale } from '../i18n';
import { rememberFind } from '../lib/chapterSearch';
import { FakeEventSource } from '../test/fakeEventSource';
import { routeFetch } from '../test/helpers';
import { renderStudio } from '../test/studio';

const tts = {
  reachable: true,
  ffmpeg: true,
  voices: [{ id: 'v', name: 'v', gender: 'male', description: '', languages: ['vi'] }],
};

beforeEach(() => {
  activateLocale('en');
  FakeEventSource.instances = [];
  vi.stubGlobal('EventSource', FakeEventSource);
  localStorage.setItem('audiobook.studio.layout.b1', JSON.stringify({ panel: { height: 320, open: true, tab: 'spellcheck' } }));
  sessionStorage.clear();
  rememberFind('b1', { pattern: '', open: false });
  Element.prototype.scrollIntoView = vi.fn();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

function baseRoutes(chapter: OpenChapter) {
  return {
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
      chapters: [{ id: 'c1', title: 'Chương 1', excluded: false, paragraphCount: 1, characterCount: 25 }],
    },
    'POST /api/studio/books/b1/scan': { chapters: [], first: { id: '', heading: '' } },
    'GET /api/studio/books/b1/dictionary': { allowEnglish: true, words: [] },
    'GET /api/studio/dictionary': { words: [] },
    '/api/studio/books/b1/chapters/c1': () => chapter,
    'POST /api/studio/books/b1/chapters/c1/spellcheck': () => ({ chapterId: 'c1', issues: [], total: 0 }),
    'PUT /api/studio/books/b1/chapters/c1/text': () => chapter,
  };
}

describe('Studio Context Proofread integration', () => {
  it('streams SSE batch progress, shows sky-blue LLM issue in panel & popover, supports Cancel and Dismiss', async () => {
    const base = '/api/studio/books/b1/chapters/c1';
    const chapter: OpenChapter = {
      id: 'c1',
      title: 'Chương 1',
      excluded: false,
      headingTitle: false,
      version: 'v1',
      paragraphs: [
        { kind: 'text', sentences: [{ id: 's1', text: 'Anh ta sử lý rất nhanh.' }] },
      ],
    };
    const llmIssue: SpellIssue = {
      id: 'ctx1:0',
      chapterId: 'c1',
      paragraphIndex: 0,
      start: 7,
      end: 12,
      original: 'sử lý',
      suggestions: ['xử lý'],
      reason: 'Use xử lý for handling issues',
      source: 'llm',
      kind: 'confusion',
    };

    let cachedIssues: SpellIssue[] = [];
    let dismissedId = '';
    let cancelled = false;
    let isRunning = false;
    routeFetch({
      ...baseRoutes(chapter),
      [`GET ${base}/proofread`]: () => ({
        chapterId: 'c1',
        model: 'qwen2.5:7b',
        configured: true,
        running: isRunning,
        issues: cachedIssues,
      }),
      [`POST ${base}/proofread`]: () => {
        isRunning = true;
        return { chapterId: 'c1', model: 'qwen2.5:7b', started: true };
      },
      [`DELETE ${base}/proofread`]: () => {
        cancelled = true;
        isRunning = false;
        return { cancelled: true };
      },
      [`POST ${base}/proofread/dismiss`]: (init?: RequestInit) => {
        dismissedId = (JSON.parse(String(init?.body)) as { issueId: string }).issueId;
        cachedIssues = [];
        return { dismissed: true };
      },
    });

    renderStudio('/books/b1/chapters/c1');

    const toolbar = await screen.findByRole('toolbar', { name: 'Chapter' });
    const startBtn = await within(toolbar).findByRole('button', { name: 'Context Proofread' });
    await userEvent.click(startBtn);

    // Emit SSE batch progress and hydrate the discovered LLM issue.
    cachedIssues = [llmIssue];
    await act(async () => {
      FakeEventSource.last.emit({
        seq: 1,
        at: '2027-01-01T00:00:00Z',
        level: 'info',
        source: 'text',
        kind: 'proofread-batch',
        bookId: 'b1',
        chapterId: 'c1',
        chunk: 1,
        chunks: 2,
        skipped: 0,
        count: 1,
        total: 1,
      });
    });

    await waitFor(() => expect(within(toolbar).getByText('Batch 1 / 2')).toBeTruthy());
    expect(screen.getByText('Use xử lý for handling issues')).toBeTruthy();

    // Cancel from toolbar stops the active run.
    await userEvent.click(within(toolbar).getByRole('button', { name: 'Cancel Context Proofread' }));
    await waitFor(() => expect(cancelled).toBe(true));

    // Dismiss from the Spell Check panel persists through the API.
    await userEvent.click(screen.getByRole('button', { name: 'Dismiss sử lý' }));
    await waitFor(() => expect(dismissedId).toBe('ctx1:0'));
    await waitFor(() => expect(screen.queryByText('Use xử lý for handling issues')).toBeNull());
  });

  it('shows Studio Settings hint when LLM is not configured and opens settings via /?settings=llm', async () => {
    const base = '/api/studio/books/b1/chapters/c1';
    const chapter: OpenChapter = {
      id: 'c1',
      title: 'Chương 1',
      excluded: false,
      headingTitle: false,
      version: 'v1',
      paragraphs: [{ kind: 'text', sentences: [{ id: 's1', text: 'Xin chào.' }] }],
    };

    routeFetch({
      ...baseRoutes(chapter),
      [`GET ${base}/proofread`]: () => ({
        chapterId: 'c1',
        model: '',
        configured: false,
        running: false,
        issues: [],
      }),
      '/api/studio/books': [],
      '/api/studio/tts?lang=en': tts,
      'GET /api/studio/llm/settings': () => ({
        configured: false,
        llmUrl: '',
        llmModel: '',
        hasToken: false,
      }),
    });

    renderStudio('/books/b1/chapters/c1');

    const toolbar = await screen.findByRole('toolbar', { name: 'Chapter' });
    await userEvent.click(await within(toolbar).findByRole('button', { name: 'Context Proofread' }));

    const links = await screen.findAllByRole('link', { name: 'Studio Settings' });
    expect(links.length).toBeGreaterThan(0);

    // Following the link opens Studio Settings on the Books page with LLM fields visible.
    await userEvent.click(links[0]);
    expect(await screen.findByRole('heading', { name: 'Context Proofread (LLM)' })).toBeTruthy();

    // Closing the popover runs onCloseSettings and clears ?settings=llm.
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('heading', { name: 'Context Proofread (LLM)' })).toBeNull());
  });

  it('closes StudioSettings via gear button and clears ?settings=llm', async () => {
    routeFetch({
      '/api/studio/books': [],
      '/api/studio/tts?lang=en': tts,
      'GET /api/studio/llm/settings': () => ({
        configured: false,
        llmUrl: '',
        llmModel: '',
        hasToken: false,
      }),
    });

    renderStudio('/?settings=llm');
    expect(await screen.findByRole('heading', { name: 'Context Proofread (LLM)' })).toBeTruthy();

    await userEvent.click(screen.getByRole('button', { name: 'Settings' }));
    await waitFor(() => expect(screen.queryByRole('heading', { name: 'Context Proofread (LLM)' })).toBeNull());
  });
});
