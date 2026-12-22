import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { remainingChapters } from '../api/narration';
import { routeFetch } from '../test/helpers';
import { FakeEventSource } from '../test/fakeEventSource';
import { choose, openMenu, openVoice, renderStudio } from '../test/studio';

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
  localStorage.setItem('audiobook.studio.layout.b1', JSON.stringify({ panel: { open: true, tab: 'narration' } }));
  const view = renderStudio(route);
  await screen.findByRole('tab', { name: /^Narration/ });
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
  it('shows them from the action bar, and narrates exactly those from the selection without a dialog', async () => {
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
    expect(await screen.findByText('1 of 2 narrated')).toBeTruthy();
    await userEvent.click(await screen.findByRole('button', { name: '1 outdated' }));
    expect(within(screen.getByRole('list', { name: 'Chapters' })).getAllByRole('link').map((a) => a.textContent)).toEqual(['Chương 1']);
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select Chương 1' }));
    const narrate = within(screen.getByRole('group', { name: 'Selected chapters' })).getByRole('button', { name: 'Narrate again' });
    await waitFor(() => expect(narrate.getAttribute('aria-disabled')).toBe('false'));
    await userEvent.click(narrate);
    await waitFor(() => expect(calls).toEqual(['{"chapters":["c1"],"replace":true}']));
    expect(screen.queryByRole('alertdialog')).toBeNull();
  });

  it('counts only included chapters', async () => {
    routeFetch({
      '/api/studio/books/b1': { ...detail, chapters: [detail.chapters[0], { ...detail.chapters[1], excluded: true }] },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': { job: null, chapters: states('stale', 'stale') },
    });
    await app();
    expect(await screen.findByRole('button', { name: '1 outdated' })).toBeTruthy();
    expect(screen.getByText('0 of 1 narrated')).toBeTruthy();
  });

  it('says Outdated in the row of the chapter, next to its dot', async () => {
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': { job: null, chapters: states('stale', 'none') },
    });
    await app();
    const row = (await screen.findByRole('link', { name: 'Chương 1' })).closest('[role="listitem"]') as HTMLElement;
    await waitFor(() => expect(within(row).getByText('Outdated')).toBeTruthy());
    expect(within(row).getByRole('img', { name: 'Outdated' })).toBeTruthy();
  });
});

describe('a voice change after pause', () => {
  it('does not offer Resume, makes Narrate remaining primary and says the voice changed', async () => {
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': {
        job: { bookId: 'b1', state: 'cancelled', chunksDone: 1, chunksTotal: 4, plan: ['c1', 'c2'], finished: ['c1'], voiceChanged: true },
        chapters: states('stale', 'stale'),
      },
    });
    await app();
    expect(await screen.findByText('Narration was paused, then the voice changed. Narrate remaining uses the new voice.')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
    expect(screen.getByRole('button', { name: 'Narrate remaining' }).className).toContain('bg-accent');
  });

  it('still offers Resume when the voice did not change', async () => {
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': { job: { bookId: 'b1', state: 'cancelled', chunksDone: 1, chunksTotal: 4, plan: ['c1', 'c2'], finished: ['c1'] }, chapters: states('ready', 'none') },
    });
    await app();
    expect(await screen.findByRole('button', { name: 'Resume' })).toBeTruthy();
    // Resume covers all that is left, so the menu does not offer the same twice.
    expect((await openMenu('Book actions')).queryByRole('menuitem', { name: 'Narrate remaining' })).toBeNull();
  });

  it('offers Narrate remaining in the menu when Resume would leave other chapters out', async () => {
    const calls: string[] = [];
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': { job: { bookId: 'b1', state: 'cancelled', chunksDone: 1, chunksTotal: 4, plan: ['c1'], finished: [] }, chapters: states('none', 'none') },
      'POST /api/studio/books/b1/narration': (init?: RequestInit) => {
        calls.push(String(init?.body));
        return { started: true };
      },
    });
    await app();
    await waitFor(async () => expect((await screen.findByRole('button', { name: 'Resume' })).getAttribute('aria-disabled')).toBe('false'));
    await choose('Book actions', 'Narrate remaining');
    await waitFor(() => expect(calls).toEqual(['{"chapters":[]}']));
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
    const popover = await openVoice();
    await userEvent.click(popover.getByRole('option', { name: /vb/ }));
    await userEvent.click(popover.getByRole('button', { name: 'Save' }));
    expect((await screen.findByRole('alert')).textContent).toContain('pause it before changing the voice');
  });

  it('reloads the Book when a job ends, so the voice matches the server', async () => {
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

describe('clearing from the Book menu', () => {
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
    let menu = await openMenu('Book actions');
    expect(await menu.findByRole('menuitem', { name: 'Clear chunk cache (3.0 MB)' })).toBeTruthy();
    await userEvent.click(menu.getByRole('menuitem', { name: 'Clear audio' }));
    expect(screen.getByRole('alertdialog').textContent).toContain('Delete audio for 2 chapters and the chunk cache (about 3.0 MB)?');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Clear audio' }));
    await waitFor(() => expect(calls).toEqual(['clear']));
    await waitFor(() => expect(screen.getAllByRole('img', { name: 'Not narrated' })).toHaveLength(2));
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Book actions' }));
    menu = await openMenu('Book actions');
    const cache = await menu.findByRole('menuitem', { name: /^Clear chunk cache \(0 B\)/ });
    expect(cache.textContent).toContain('Nothing to clear');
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
    await screen.findByText('2 of 2 narrated');
    const menu = await openMenu('Book actions');
    await userEvent.click(await menu.findByRole('menuitem', { name: 'Clear chunk cache (3.0 MB)' }));
    expect(screen.getByRole('alertdialog').textContent).toContain('Narrated audio stays');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Clear chunk cache' }));
    expect((await screen.findByRole('alert')).textContent).toContain('pause it first');
  });

  it('waits while narration runs and while it is paused', async () => {
    const job = { bookId: 'b1', state: 'running', chunksDone: 1, chunksTotal: 2, plan: ['c1', 'c2'], finished: ['c1'] };
    let state = 'running';
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': () => ({ job: { ...job, state }, chapters: states('ready', 'none') }),
      '/api/studio/books/b1/narration/storage': storage,
    });
    const { unmount } = await app();
    await screen.findByRole('button', { name: 'Pause' });
    const menu = await openMenu('Book actions');
    for (const name of [/^Clear audio/, /^Clear chunk cache/]) {
      const item = menu.getByRole('menuitem', { name });
      expect(item.textContent).toContain('Pause narration to clear');
      await userEvent.click(item);
    }
    expect(screen.queryByRole('alertdialog')).toBeNull();
    unmount();
    state = 'cancelled';
    await app();
    await screen.findByRole('button', { name: 'Resume' });
    await waitFor(async () => {
      const item = (screen.queryByRole('menu') ? within(screen.getByRole('menu')) : await openMenu('Book actions')).getByRole('menuitem', { name: /^Clear audio/ });
      expect(item.textContent).toContain('Narration is paused');
    });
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
    await screen.findByText('2 of 2 narrated');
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
      '/api/studio/books/b1/narration/storage': storage,
      'DELETE /api/studio/books/b1/chapters/c1/narration/audio': () => {
        calls.push('chapter');
        return { chapters: 1, bytes: 3 };
      },
    });
    renderStudio('/books/b1/chapters/c1');
    await screen.findByText('Xin chào.');
    await waitFor(async () => {
      if (!screen.queryByRole('menu')) await openMenu('Chapter actions');
      expect(screen.getByRole('menuitem', { name: 'Clear audio' })).toBeTruthy();
    });
    await userEvent.click(screen.getByRole('menuitem', { name: 'Clear audio' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Clear audio' }));
    await waitFor(() => expect(calls).toEqual(['chapter']));
  });
});
