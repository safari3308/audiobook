import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { formatBytes } from '../api/publish';
import { openSaver, resetSavers } from '../lib/saver';
import { routeFetch } from '../test/helpers';
import { choose, renderStudio } from '../test/studio';

beforeEach(() => activateLocale('en'));
afterEach(() => vi.unstubAllGlobals());

const detail = {
  id: 'b1', title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi', voice: '', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: 1, createdAt: '', updatedAt: '1',
  chapters: [{ id: 'c1', title: 'Chương 1', excluded: false, paragraphCount: 3, characterCount: 120 }],
};
const base = {
  '/api/studio/books/b1': detail,
  '/api/studio/books/b1/narration': { job: null, chapters: [] },
  '/api/studio/tts?lang=vi': { reachable: true, ffmpeg: true, voices: [] },
  '/api/studio/publish': { configured: true, target: 'books.example.com' },
};
const none = { state: 'none', target: 'books.example.com', job: null };
const job = (over: object) => ({ bookId: 'b1', state: 'running', filesDone: 0, filesTotal: 0, bytesDone: 0, bytesTotal: 0, ...over });

async function app() {
  const view = renderStudio('/books/b1');
  await choose('Book actions', 'Publish');
  return view;
}

describe('PublishPanel', () => {
  it('formats bytes', () => {
    expect(formatBytes(10)).toBe('10 B');
    expect(formatBytes(1536)).toBe('1.5 KB');
    expect(formatBytes(5 * 1024 * 1024)).toBe('5.0 MB');
    expect(formatBytes(50 * 1024 * 1024)).toBe('50 MB');
    expect(formatBytes(3 * 1024 ** 3)).toBe('3.0 GB');
    expect(formatBytes(5000 * 1024 ** 3)).toBe('5000 GB');
  });

  it('explains how to configure a target', async () => {
    routeFetch({ ...base, '/api/studio/publish': { configured: false, target: '' } , '/api/studio/pairing': { state: 'environment', host: '', address: '', fixedAddress: false, name: 'mac' } });
    await app();
    expect(await screen.findByText(/AUDIOBOOK_PUBLISH_URL/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Publish' })).toBeNull();
  });

  it('shows a config error', async () => {
    routeFetch({ ...base, '/api/studio/publish': () => new Response(JSON.stringify({ error: 'boom' }), { status: 500 }) });
    await app();
    expect(await screen.findByText('boom')).toBeTruthy();
  });

  it('publishes a book that is not published yet', async () => {
    let started = '';
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': none,
      'POST /api/studio/books/b1/publish': (init?: RequestInit) => {
        started = String(init?.body);
        return { started: true };
      },
    });
    await app();
    expect(await screen.findByText('Not published yet.')).toBeTruthy();
    expect(screen.getByText(/books.example.com/)).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Publish' }));
    await waitFor(() => expect(started).toBe('{"overwrite":false}'));
  });

  it('asks the status again after typed text is saved', async () => {
    let saved = false;
    const chapter = { id: 'c1', title: 'Chương 1', excluded: false, version: 'v1', paragraphs: [{ kind: 'text', sentences: [{ id: 's1', text: 'Một.' }] }] };
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': () => ({ ...none, state: saved ? 'changed' : 'published' }),
      'PUT /api/studio/books/b1/chapters/c1/text': () => {
        saved = true;
        return { ...chapter, version: 'v2' };
      },
    });
    await app();
    expect(await screen.findByText('Published and up to date.')).toBeTruthy();
    const saver = openSaver('b1', chapter as never);
    saver.edit({ ...saver.draft, title: 'Chương một' });
    await act(async () => void (await saver.flush()));
    expect(await screen.findByText(/this book changed since/, {}, { timeout: 4000 })).toBeTruthy();
    resetSavers();
  });

  it('shows progress and cancels', async () => {
    let cancelled = false;
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': { ...none, job: job({ filesDone: 2, filesTotal: 5, bytesDone: 2048, bytesTotal: 10240 }) },
      'DELETE /api/studio/books/b1/publish/job': () => {
        cancelled = true;
        return 204;
      },
    });
    await app();
    expect(await screen.findByText(/Uploading 2 of 5 files/)).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Cancel publishing' }));
    await waitFor(() => expect(cancelled).toBe(true));
  });

  it('asks before replacing a published book, and can back out', async () => {
    const bodies: string[] = [];
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': {
        ...none,
        job: job({ state: 'conflict', existing: { id: 'b1', title: 'Dế Mèn', publishedAt: '' } }),
      },
      'POST /api/studio/books/b1/publish': (init?: RequestInit) => {
        bodies.push(String(init?.body));
        return { started: true };
      },
    });
    await app();
    expect(screen.queryByRole('alertdialog')).toBeNull(); // a stale conflict never opens the dialog by itself
    await userEvent.click(await screen.findByRole('button', { name: 'Publish' }));
    bodies.length = 0;
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog.textContent).toContain('already published on books.example.com');
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(bodies).toEqual([]);

    await userEvent.click(screen.getByRole('button', { name: 'Publish' }));
    await waitFor(() => expect(bodies).toEqual(['{"overwrite":false}']));
    expect(await screen.findByRole('alertdialog')).toBeTruthy();
  });

  it('confirms the replacement', async () => {
    const bodies: string[] = [];
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': { ...none, job: job({ state: 'conflict', existing: { id: 'b1', title: 'T', publishedAt: '' } }) },
      'POST /api/studio/books/b1/publish': (init?: RequestInit) => {
        bodies.push(String(init?.body));
        return { started: true };
      },
    });
    await app();
    await userEvent.click(await screen.findByRole('button', { name: 'Publish' }));
    await screen.findByRole('alertdialog');
    bodies.length = 0;
    await userEvent.click(screen.getByRole('button', { name: 'Replace' }));
    await waitFor(() => expect(bodies).toEqual(['{"overwrite":true}']));
  });

  it('shows state, republishes and unpublishes after confirmation', async () => {
    let gone = false;
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': { state: 'changed', target: 'books.example.com', publishedAt: '2026-12-20T00:00:00Z', job: job({ state: 'done' }) },
      'DELETE /api/studio/books/b1/publish': () => {
        gone = true;
        return 204;
      },
    });
    await app();
    expect(await screen.findByText(/changed since/)).toBeTruthy();
    expect(screen.getByText(/Only new or changed files/)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Publish again' })).toBeTruthy();

    await userEvent.click(screen.getByRole('button', { name: 'Unpublish' }));
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(gone).toBe(false);
    await userEvent.click(screen.getByRole('button', { name: 'Unpublish' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Unpublish' }));
    await waitFor(() => expect(gone).toBe(true));
  });

  it('shows up-to-date, failed and cancelled states and action errors', async () => {
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': { state: 'published', target: 'books.example.com', job: job({ state: 'failed', error: 'hosting answered 401' }) },
      'POST /api/studio/books/b1/publish': () => new Response(JSON.stringify({ error: 'narrate first' }), { status: 400 }),
    });
    await app();
    expect(await screen.findByText('Published and up to date.')).toBeTruthy();
    expect(screen.getByText('hosting answered 401')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Publish again' }));
    expect(await screen.findByText('narrate first')).toBeTruthy();
  });

  it('shows cancelled and generic failures', async () => {
    routeFetch({ ...base, '/api/studio/books/b1/publish': { ...none, job: job({ state: 'cancelled' }) } });
    const { unmount } = await app();
    expect(await screen.findByText(/Publishing cancelled/)).toBeTruthy();
    unmount();
    routeFetch({ ...base, '/api/studio/books/b1/publish': { ...none, job: job({ state: 'failed' }) } });
    await app();
    expect(await screen.findByText('Publishing failed.')).toBeTruthy();
  });

  it('shows a status error', async () => {
    routeFetch({ ...base });
    await app();
    expect(await screen.findByText(/not found/)).toBeTruthy();
  });
});

describe('PublishPanel readiness', () => {
  const readiness = (over: object) => ({ included: 3, ready: 3, textOnly: 0, narratedText: 3, notReady: [], ...over });

  it('says all Chapters to narrate are ready and shows when it was last published', async () => {
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': { state: 'published', publishedAt: '2026-12-20T14:14:00Z', target: 'books.example.com', job: null },
      '/api/studio/books/b1/publish/readiness': readiness({}),
    });
    await app();
    expect(await screen.findByText('All 3 chapters set to Narrate are narrated and ready.')).toBeTruthy();
    expect(screen.getByText(/Last published/)).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Publish again' }) as HTMLButtonElement).disabled).toBe(false);
  });

  it('lists chapters that are not ready, links to them and disables Publish', async () => {
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': none,
      '/api/studio/books/b1/publish/readiness': readiness({
        ready: 1, notReady: [{ id: 'c1', title: 'Chương 1', state: 'stale' }],
      }),
    });
    await app();
    expect(await screen.findByText(/2 of 3 chapters set to Narrate have no up-to-date audio/)).toBeTruthy();
    const warning = screen.getByText(/2 of 3 chapters set to Narrate/).parentElement as HTMLElement;
    expect(within(warning).getByRole('link', { name: 'Chương 1' }).getAttribute('href')).toBe('/books/b1/chapters/c1');
    expect(screen.getByText('and 1 more')).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Publish' }) as HTMLButtonElement).disabled).toBe(true);
  });


  it('says how many Chapters are published as text only', async () => {
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': none,
      '/api/studio/books/b1/publish/readiness': readiness({ included: 1, ready: 1, textOnly: 2, narratedText: 1 }),
    });
    await app();
    expect(await screen.findByText('The 1 chapter set to Narrate is narrated and ready.')).toBeTruthy();
    expect(screen.getByText('2 chapters are published as text only.')).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Publish' }) as HTMLButtonElement).disabled).toBe(false);
  });

  it('blocks Publish when no Chapter of the text is set to Narrate', async () => {
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': none,
      '/api/studio/books/b1/publish/readiness': readiness({ included: 1, ready: 1, textOnly: 2, narratedText: 0 }),
    });
    await app();
    expect(await screen.findByText(/No chapter of the text is set to Narrate/)).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Publish' }) as HTMLButtonElement).disabled).toBe(true);
  });

  it.each([
    ['files', /needs at least 20003 files and Hosting accepts at most 20000/],
    ['size', /over Hosting's size limit/],
  ])('blocks Publish and says why when the Book is over the %s limit', async (overLimit, message) => {
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': none,
      '/api/studio/books/b1/publish/readiness': readiness({ files: 20003, maxFiles: 20000, overLimit }),
    });
    await app();
    expect((await screen.findByText(message)).getAttribute('role')).toBe('alert');
    expect((screen.getByRole('button', { name: 'Publish' }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('leaves Publish to the server when the readiness check fails', async () => {
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': none,
      '/api/studio/books/b1/publish/readiness': () => new Response('{}', { status: 500 }),
    });
    await app();
    await waitFor(() => expect((screen.getByRole('button', { name: 'Publish' }) as HTMLButtonElement).disabled).toBe(false));
    expect(screen.queryByText(/narrated and ready/)).toBeNull();
  });
});
