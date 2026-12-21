import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Route, Routes } from 'react-router-dom';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { remainingChapters } from '../api/narration';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { FakeEventSource } from '../test/fakeEventSource';
import { BookPage } from './BookPage';
import { ChapterPage } from './ChapterPage';

beforeEach(() => activateLocale('en'));
afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const detail = {
  id: 'b1', title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi', voice: 'va', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: 2, createdAt: '', updatedAt: '1',
  chapters: [
    { id: 'c1', title: 'Chương 1', excluded: false, paragraphCount: 3, characterCount: 120 },
    { id: 'c2', title: 'Chương 2', excluded: false, paragraphCount: 1, characterCount: 40 },
  ],
};
const voices = [
  { id: 'va', name: 'va', gender: 'male', description: '', languages: ['vi'] },
  { id: 'vb', name: 'vb', gender: 'male', description: '', languages: ['vi'] },
];
const tts = { reachable: true, ffmpeg: true, voices };
const ttsRoute = '/api/studio/tts?lang=vi';
const states = (a: string, b: string) => [
  { id: 'c1', state: a, parts: a === 'none' ? 0 : 1, durationSeconds: 10 },
  { id: 'c2', state: b, parts: b === 'none' ? 0 : 1, durationSeconds: 10 },
];
const storage = { audioChapters: 2, audioBytes: 1024 * 1024, cacheBytes: 3 * 1024 * 1024, chapters: { c1: { hasAudio: true, audioBytes: 1, cacheBytes: 2 } } };

async function app(route = '/books/b1') {
  const view = renderWithProviders(
    <Routes>
      <Route path="books/:id" element={<BookPage />} />
      <Route path="books/:id/chapters/:cid" element={<ChapterPage />} />
    </Routes>,
    route
  );
  await userEvent.click(await screen.findByRole('tab', { name: /^Narration/ }));
  return view;
}

describe('remainingChapters', () => {
  it('has nothing to resume after a voice change', () => {
    const job = { bookId: 'b1', state: 'cancelled' as const, chunksDone: 1, chunksTotal: 4, plan: ['c1', 'c2'], finished: ['c1'] };
    expect(remainingChapters(job)).toEqual(['c2']);
    expect(remainingChapters({ ...job, voiceChanged: true })).toEqual([]);
  });
});

describe('outdated chapters', () => {
  it('offers Narrate them now, which starts exactly the outdated chapters without a dialog', async () => {
    const calls: string[] = [];
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': { job: null, chapters: states('stale', 'ready') },
      'POST /api/studio/books/b1/narration': (init?: RequestInit) => {
        calls.push(String(init?.body));
        return { started: true };
      },
    });
    await app();
    expect(await screen.findByText('1 chapter is outdated')).toBeTruthy();
    const button = await screen.findByRole('button', { name: 'Narrate them now' });
    await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false));
    await userEvent.click(button);
    await waitFor(() => expect(calls).toEqual(['{"chapters":["c1"]}']));
    expect(screen.queryByRole('alertdialog')).toBeNull();
  });

  it('counts only included chapters and hides the banner while the voice has an unsaved change', async () => {
    routeFetch({
      '/api/studio/books/b1': { ...detail, chapters: [detail.chapters[0], { ...detail.chapters[1], excluded: true }] },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': { job: null, chapters: states('stale', 'stale') },
    });
    await app();
    expect(await screen.findByText('1 chapter is outdated')).toBeTruthy();
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Narrator voice' }), 'vb');
    expect(screen.queryByText('1 chapter is outdated')).toBeNull();
  });

  it('shows the Outdated pill on its own line in the chapter list', async () => {
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': { job: null, chapters: states('stale', 'none') },
    });
    await app();
    const pill = await screen.findByText('Outdated', { selector: 'span' });
    expect(pill.parentElement?.tagName).toBe('P');
    expect(pill.parentElement?.textContent).toBe('Outdated');
    expect(within(pill.closest('[role="listitem"]') as HTMLElement).getByText('120 characters').parentElement).not.toBe(pill.parentElement);
  });
});

describe('a voice change after pause', () => {
  it('does not offer Resume, makes Narrate all primary and says the voice changed', async () => {
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': {
        job: { bookId: 'b1', state: 'cancelled', chunksDone: 1, chunksTotal: 4, plan: ['c1', 'c2'], finished: ['c1'], voiceChanged: true },
        chapters: states('stale', 'stale'),
      },
    });
    await app();
    expect(await screen.findByText('Narration was paused, then the voice changed. Narrate all uses the new voice.')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
    expect(screen.getByRole('button', { name: 'Narrate all chapters' }).className).toContain('bg-accent');
  });

  it('still offers Resume when the voice did not change', async () => {
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': { job: { bookId: 'b1', state: 'cancelled', chunksDone: 1, chunksTotal: 4, plan: ['c1', 'c2'], finished: ['c1'] }, chapters: states('ready', 'none') },
    });
    await app();
    expect(await screen.findByRole('button', { name: 'Resume' })).toBeTruthy();
  });
});

describe('saving the voice', () => {
  it('shows the refusal when a job is running on the server', async () => {
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': { job: null, chapters: states('ready', 'ready') },
      'PUT /api/studio/books/b1/voice': () => new Response(JSON.stringify({ error: 'narration is running for this book; pause it before changing the voice' }), { status: 409 }),
    });
    await app();
    await userEvent.selectOptions(await screen.findByRole('combobox', { name: 'Narrator voice' }), 'vb');
    await userEvent.click(screen.getByRole('button', { name: 'Save voice' }));
    expect((await screen.findByRole('alert')).textContent).toContain('pause it before changing the voice');
  });

  it('reloads the Book when a job ends, so the voice select matches the server', async () => {
    FakeEventSource.instances = [];
    vi.stubGlobal('EventSource', FakeEventSource);
    let bookReads = 0;
    let job: unknown = { bookId: 'b1', state: 'running', chunksDone: 1, chunksTotal: 2, plan: ['c1'], finished: [] };
    routeFetch({
      '/api/studio/books/b1': () => {
        bookReads++;
        return detail;
      },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': () => ({ job, chapters: states('none', 'none') }),
    });
    await app();
    await screen.findAllByText('Narrating 0 of 1 chapters');
    const before = bookReads;
    job = { bookId: 'b1', state: 'done', chunksDone: 2, chunksTotal: 2, plan: ['c1'], finished: ['c1'] };
    act(() => {
      FakeEventSource.last.open();
      FakeEventSource.last.emit({ seq: 5, kind: 'job-ended', bookId: 'b1' });
    });
    await waitFor(() => expect(bookReads).toBeGreaterThan(before));
  });
});

describe('Clear audio on the Narration tab', () => {
  it('clears after a confirm, then reloads narration, sizes and the Book', async () => {
    const calls: string[] = [];
    let cleared = false;
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': () => ({ job: null, chapters: cleared ? states('none', 'none') : states('ready', 'ready') }),
      '/api/studio/books/b1/narration/storage': () => (cleared ? { audioChapters: 0, audioBytes: 0, cacheBytes: 0, chapters: {} } : storage),
      'DELETE /api/studio/books/b1/narration/audio': () => {
        calls.push('clear');
        cleared = true;
        return { chapters: 2, bytes: 4 * 1024 * 1024 };
      },
    });
    await app();
    expect(await screen.findByText('Chunk cache: 3.0 MB')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Clear audio' }));
    expect(screen.getByRole('alertdialog').textContent).toContain('Delete audio for 2 chapters and the chunk cache (about 3.0 MB)?');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Clear audio' }));
    await waitFor(() => expect(calls).toEqual(['clear']));
    expect(await screen.findByText('Chunk cache: 0 B')).toBeTruthy();
    expect((await screen.findAllByText('Not narrated')).length).toBe(2);
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Clear audio' }));
  });

  it('shows the refusal when the server says a job is running', async () => {
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': { job: null, chapters: states('ready', 'ready') },
      '/api/studio/books/b1/narration/storage': storage,
      'DELETE /api/studio/books/b1/narration/cache': () => new Response(JSON.stringify({ error: 'narration is running for this book; pause it first' }), { status: 409 }),
    });
    await app();
    await screen.findByText('Chunk cache: 3.0 MB');
    await userEvent.click(screen.getByRole('button', { name: 'Clear chunk cache' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Clear chunk cache' }));
    expect((await screen.findByRole('alert')).textContent).toContain('pause it first');
  });

  it('reloads when another tab clears audio', async () => {
    FakeEventSource.instances = [];
    vi.stubGlobal('EventSource', FakeEventSource);
    let reads = 0;
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': () => {
        reads++;
        return { job: null, chapters: states('ready', 'ready') };
      },
    });
    await app();
    await screen.findByRole('button', { name: 'Clear audio' });
    const before = reads;
    act(() => {
      FakeEventSource.last.open();
      FakeEventSource.last.emit({ seq: 9, kind: 'audio-cleared', bookId: 'b1' });
    });
    await waitFor(() => expect(reads).toBeGreaterThan(before));
  });
});

describe('Clear audio on a chapter', () => {
  it('clears one chapter through the chapter page', async () => {
    const calls: string[] = [];
    routeFetch({
      '/api/studio/books/b1': detail,
      '/api/studio/books/b1/chapters/c1': { id: 'c1', title: 'Chương 1', excluded: false, paragraphs: [{ index: 0, kind: 'text', sentences: [{ id: 's1', text: 'Xin chào.' }], text: 'Xin chào.' }] },
      '/api/studio/books/b1/narration': { job: null, chapters: states('ready', 'none') },
      '/api/studio/books/b1/chapters/c1/narration/storage': storage.chapters.c1,
      'DELETE /api/studio/books/b1/chapters/c1/narration/audio': () => {
        calls.push('chapter');
        return { chapters: 1, bytes: 3 };
      },
    });
    renderWithProviders(
      <Routes>
        <Route path="books/:id/chapters/:cid" element={<ChapterPage />} />
      </Routes>,
      '/books/b1/chapters/c1'
    );
    await userEvent.click(await screen.findByRole('button', { name: 'Clear audio' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Clear audio' }));
    await waitFor(() => expect(calls).toEqual(['chapter']));
  });
});
