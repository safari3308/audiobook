import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { OpenChapter } from '../api/books';
import { activateLocale } from '../i18n';
import { rememberFind } from '../lib/chapterSearch';
import { FAST_VIEW_MIN_PARAGRAPHS } from '../lib/fastView';
import { findEditor, write } from '../test/editor';
import { routeFetch } from '../test/helpers';
import { renderStudio } from '../test/studio';

const stat = (id: string, title: string, extra = {}) => ({
  id,
  title,
  excluded: false,
  paragraphCount: 2,
  characterCount: 40,
  ...extra,
});

const tts = {
  reachable: true,
  ffmpeg: true,
  voices: [{ id: 'v', name: 'v', gender: 'male', description: '', languages: ['en'] }],
};

beforeEach(() => {
  activateLocale('en');
  sessionStorage.clear();
  rememberFind('b1', { pattern: '', open: false });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

async function choose(menu: string, item: string) {
  await userEvent.click(await screen.findByRole('button', { name: menu }));
  await userEvent.click(within(await screen.findByRole('menu', { name: menu })).getByRole('menuitem', { name: item }));
}

describe('Studio Markdown Round-trip', () => {
  it('flushes dirty Tiptap draft before Copy Markdown and applies changes reloading chapter', async () => {
    const writeText = vi.fn(async () => {});
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    const events: string[] = [];
    const base = '/api/studio/books/b1/chapters/c1';
    let currentText = 'Hello world.';
    let chapter: OpenChapter = {
      id: 'c1',
      title: 'Chapter 1',
      excluded: false,
      headingTitle: false,
      version: 'v1',
      paragraphs: [{ kind: 'text', sentences: [{ id: 's1', text: currentText }] }],
    };

    routeFetch({
      '/api/studio/tts?lang=en': tts,
      '/api/studio/books/b1/narration': { job: null, chapters: [] },
      '/api/studio/books/b1': {
        id: 'b1',
        title: 'Test Book',
        author: '',
        language: 'en',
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
        chapters: [stat('c1', 'Chapter 1')],
      },
      'POST /api/studio/books/b1/scan': { chapters: [], first: { id: '', heading: '' } },
      [`PUT ${base}/text`]: (init?: RequestInit) => {
        events.push('flush-save');
        const body = JSON.parse(String(init?.body)) as { paragraphs: { text: string }[] };
        currentText = body.paragraphs[0]?.text ?? currentText;
        chapter = {
          ...chapter,
          version: 'v2',
          paragraphs: [{ kind: 'text', sentences: [{ id: 's1', text: currentText }] }],
        };
        return { ...chapter };
      },
      [base]: () => ({ ...chapter }),
      [`GET ${base}/markdown`]: () => {
        events.push('get-markdown');
        return { version: chapter.version, markdown: currentText };
      },
      [`POST ${base}/markdown/preview`]: (init?: RequestInit) => {
        const body = JSON.parse(String(init?.body)) as { markdown: string };
        return {
          version: chapter.version,
          summary: {
            unchanged: 0,
            modified: 1,
            added: 0,
            removed: 0,
            beforeParagraphs: 1,
            afterParagraphs: 1,
            beforeChars: currentText.length,
            afterChars: body.markdown.length,
            changed: true,
          },
          warnings: { paragraphCountChanged: false, largeShrink: false, audioOutdated: false },
          diff: [{ kind: 'modified', before: currentText, after: body.markdown, beforeIndex: 0, afterIndex: 0 }],
        };
      },
      [`POST ${base}/markdown/apply`]: (init?: RequestInit) => {
        const body = JSON.parse(String(init?.body)) as { base: string; markdown: string };
        events.push(`apply:${body.base}`);
        currentText = body.markdown;
        chapter = {
          ...chapter,
          version: 'v3',
          paragraphs: [{ kind: 'text', sentences: [{ id: 's1', text: currentText }] }],
        };
        return { ...chapter };
      },
    });

    renderStudio('/books/b1/chapters/c1');
    const editor = await findEditor();
    write(editor, 'Unsaved edit.');

    await choose('Chapter actions', 'Copy Markdown');
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('Unsaved edit.Hello world.'));
    expect(events.slice(0, 2)).toEqual(['flush-save', 'get-markdown']);
    expect(screen.getByText('Markdown copied to clipboard.')).toBeTruthy();

    await choose('Chapter actions', 'Replace from Markdown…');
    const textarea = await screen.findByRole('textbox', { name: 'Pasted Markdown' });
    fireEvent.change(textarea, { target: { value: 'Proofread edit.' } });
    await userEvent.click(screen.getByRole('button', { name: 'Preview changes' }));
    await screen.findByTestId('markdown-summary');

    await userEvent.click(screen.getByRole('button', { name: 'Apply changes' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(events).toContain('apply:v2');
    await waitFor(() => expect(screen.getByTestId('chapter-text').textContent).toContain('Proofread edit.'));
  });

  it('works in Fast View and reloads the large chapter after applying Markdown', async () => {
    const base = '/api/studio/books/b1/chapters/c1';
    const initialParas = Array.from({ length: FAST_VIEW_MIN_PARAGRAPHS }, (_, i) => ({
      kind: 'text' as const,
      sentences: [{ id: `s${i}`, text: i === 0 ? 'Opening line.' : `Paragraph ${i + 1}.` }],
    }));
    let chapter: OpenChapter = {
      id: 'c1',
      title: 'Huge Chapter',
      excluded: false,
      headingTitle: false,
      version: 'fv1',
      paragraphs: initialParas,
    };

    routeFetch({
      '/api/studio/tts?lang=en': tts,
      '/api/studio/books/b1/narration': { job: null, chapters: [] },
      '/api/studio/books/b1': {
        id: 'b1',
        title: 'Test Book',
        author: '',
        language: 'en',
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
        chapters: [stat('c1', 'Huge Chapter', { paragraphCount: FAST_VIEW_MIN_PARAGRAPHS })],
      },
      'POST /api/studio/books/b1/scan': { chapters: [], first: { id: '', heading: '' } },
      [base]: () => ({ ...chapter }),
      [`GET ${base}/markdown`]: () => ({ version: chapter.version, markdown: 'Opening line.' }),
      [`POST ${base}/markdown/preview`]: () => ({
        version: chapter.version,
        summary: {
          unchanged: FAST_VIEW_MIN_PARAGRAPHS - 1,
          modified: 1,
          added: 0,
          removed: 0,
          beforeParagraphs: FAST_VIEW_MIN_PARAGRAPHS,
          afterParagraphs: FAST_VIEW_MIN_PARAGRAPHS,
          beforeChars: 5000,
          afterChars: 5010,
          changed: true,
        },
        warnings: { paragraphCountChanged: false, largeShrink: false, audioOutdated: false },
        diff: [{ kind: 'modified', before: 'Opening line.', after: 'Corrected opening line.', beforeIndex: 0, afterIndex: 0 }],
      }),
      [`POST ${base}/markdown/apply`]: () => {
        chapter = {
          ...chapter,
          version: 'fv2',
          paragraphs: [
            { kind: 'text', sentences: [{ id: 's0', text: 'Corrected opening line.' }] },
            ...initialParas.slice(1),
          ],
        };
        return { ...chapter };
      },
    });

    renderStudio('/books/b1/chapters/c1');
    await screen.findByTestId('fast-view-banner');
    await choose('Chapter actions', 'Replace from Markdown…');
    const textarea = await screen.findByRole('textbox', { name: 'Pasted Markdown' });
    fireEvent.change(textarea, { target: { value: 'Corrected opening line.' } });
    await userEvent.click(screen.getByRole('button', { name: 'Preview changes' }));
    await screen.findByTestId('markdown-summary');
    await userEvent.click(screen.getByRole('button', { name: 'Apply changes' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await waitFor(() => expect(screen.getByTestId('fast-chapter-view').textContent).toContain('Corrected opening line.'));
  });

  it('offers Copy Markdown and Replace from Markdown on Introduction chapters', async () => {
    const base = '/api/studio/books/b1/chapters/intro';
    routeFetch({
      '/api/studio/tts?lang=en': tts,
      '/api/studio/books/b1/narration': { job: null, chapters: [] },
      '/api/studio/books/b1': {
        id: 'b1',
        title: 'Test Book',
        author: '',
        language: 'en',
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
        chapters: [stat('intro', 'Introduction', { kind: 'introduction' })],
      },
      'POST /api/studio/books/b1/scan': { chapters: [], first: { id: '', heading: '' } },
      [base]: {
        id: 'intro',
        title: 'Introduction',
        excluded: false,
        headingTitle: false,
        kind: 'introduction',
        version: 'i1',
        paragraphs: [{ kind: 'text', sentences: [{ id: 's1', text: 'Intro text.' }] }],
      },
    });

    renderStudio('/books/b1/chapters/intro');
    await findEditor();
    await userEvent.click(await screen.findByRole('button', { name: 'Chapter actions' }));
    const menu = await screen.findByRole('menu', { name: 'Chapter actions' });
    expect(within(menu).getByRole('menuitem', { name: 'Copy Markdown' })).toBeTruthy();
    expect(within(menu).getByRole('menuitem', { name: 'Replace from Markdown…' })).toBeTruthy();
  });
});
