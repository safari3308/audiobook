import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { formatBytes } from '../api/publish';
import { openSaver, resetSavers } from '../lib/saver';
import { FakeEventSource } from '../test/fakeEventSource';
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
const job = (over: object) => ({ id: 1, bookId: 'b1', state: 'running', filesDone: 0, filesTotal: 0, bytesDone: 0, bytesTotal: 0, ...over });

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
        return { started: true, job: 1 };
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

  it('asks the status again after a narration that started and ended between two answers', async () => {
    vi.stubGlobal('EventSource', FakeEventSource);
    let narrated = 'first';
    routeFetch({
      ...base,
      '/api/studio/books/b1/narration': () => ({ job: { id: narrated, state: 'done' }, chapters: [] }),
      '/api/studio/books/b1/publish': () => ({ ...none, state: narrated === 'first' ? 'published' : 'changed' }),
    });
    await app();
    expect(await screen.findByText('Published and up to date.')).toBeTruthy();
    narrated = 'second';
    act(() => {
      FakeEventSource.last.open();
      FakeEventSource.last.snapshot([]);
      FakeEventSource.last.emit({ seq: 1, kind: 'job-ended', bookId: 'b1' } as never);
    });
    expect(await screen.findByText(/this book changed since/)).toBeTruthy();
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
        job: job({ state: 'conflict', replace: true, existing: { id: 'b1', title: 'Dế Mèn', publishedAt: '' } }),
      },
      'POST /api/studio/books/b1/publish': (init?: RequestInit) => {
        bodies.push(String(init?.body));
        return { started: true, job: 1 };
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
      '/api/studio/books/b1/publish': { ...none, job: job({ state: 'conflict', replace: true, existing: { id: 'b1', title: 'T', publishedAt: '' } }) },
      'POST /api/studio/books/b1/publish': (init?: RequestInit) => {
        bodies.push(String(init?.body));
        return { started: true, job: 1 };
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

  it.each([
    ['says the space Hosting frees', { frees: [{ storage: 'cloud', bytes: 1_700 }, { storage: 'nas', bytes: 421e6 }] }, ' This frees 1.7 KB in cloud and 421 MB in nas.'],
    ['leaves the space out when Hosting cannot say', { frees: [] }, ''],
  ])('asks the same facts as Hosting before an unpublish and %s', async (_, frees, space) => {
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': { state: 'published', target: 'books.example.com', publishedAt: '2026-12-20T00:00:00Z', job: null },
      '/api/studio/books/b1/publish/frees': frees,
    });
    await app();
    await userEvent.click(await screen.findByRole('button', { name: 'Unpublish' }));
    const question = screen.getByRole('alertdialog');
    const facts = `Listeners cannot open "Dế Mèn" any more. Their Progress and Bookmarks are kept. The Book in Studio is not touched and can be published again.${space}`;
    await waitFor(() => expect(question.textContent).toContain(facts));
    if (!space) expect(question.textContent).not.toContain('This frees');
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

  it.each([
    ['storage-full', 'storage "NAS" is full: this publish needs 2.0 GB and 1.0 GB is free', 'Not enough free space in the storage.'],
    ['storage-unavailable', 'storage "NAS" is still deleting files this Book needs; try again in about 10 minutes', 'The storage cannot be used right now.'],
  ])('shows what Hosting says for %s', async (code, error, lead) => {
    routeFetch({ ...base, '/api/studio/books/b1/publish': { ...none, job: job({ state: 'failed', code, error }) } });
    await app();
    expect((await screen.findByText(lead, { exact: false })).textContent).toBe(`${lead} ${error}`);
  });

  it('shows a status error', async () => {
    routeFetch({ ...base });
    await app();
    expect(await screen.findByText(/not found/)).toBeTruthy();
  });
});

describe('PublishPanel readiness', () => {
  const readiness = (over: object) => ({ included: 3, ready: 3, textOnly: 0, narratedText: 3, readyText: 3, earlierVoice: 0, lose: { count: 0, chapters: [], key: '' }, files: 10, filesWithAllAudio: 10, maxFiles: 20000, overLimit: '', overLimitLater: '', ...over });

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

  const lost = { count: 3, key: 'k1', chapters: [{ id: 'c1', title: 'Chương 1', reason: 'text' }, { id: 'c2', title: 'Chương 2', reason: 'none' }] };

  async function steps(ready: () => object, job: () => object | null = () => null, post?: (body: string) => Response | object) {
    const bodies: string[] = [];
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': () => ({ ...none, job: job() }),
      '/api/studio/books/b1/publish/readiness': ready,
      'POST /api/studio/books/b1/publish': (init?: RequestInit) => {
        bodies.push(String(init?.body));
        return post?.(String(init?.body)) ?? { started: true, job: 1 };
      },
    });
    await app();
    return bodies;
  }
  const button = () => screen.getByRole('button', { name: 'Publish' }) as HTMLButtonElement;

  it('says how much audio goes out and which was made with an earlier voice', async () => {
    await steps(() => readiness({ included: 2000, ready: 120, readyText: 120, earlierVoice: 10 }));
    expect(await screen.findByText('Audio for 120 of 2,000 chapters. The others are published as text; publish again when more are narrated.')).toBeTruthy();
    expect(screen.getByText('10 chapters have audio made with an earlier voice or speed. They are published with that audio.')).toBeTruthy();
    expect(button().disabled).toBe(false);
  });

  it('blocks Publish while no Chapter of the text has audio', async () => {
    await steps(() => readiness({ ready: 0, readyText: 0 }));
    expect(await screen.findByText(/No chapter of the text has audio yet/)).toBeTruthy();
    expect(button().disabled).toBe(true);
  });

  it('warns about the limit of the Book with all its audio and still publishes', async () => {
    await steps(() => readiness({ filesWithAllAudio: 20004, overLimitLater: 'files' }));
    expect(await screen.findByText(/at least 20,004 files and Hosting accepts at most 20,000/)).toBeTruthy();
    expect(button().disabled).toBe(false);
  });

  it('warns about the size of the Book with all its audio', async () => {
    await steps(() => readiness({ overLimitLater: 'size' }));
    expect(await screen.findByText(/With audio for every chapter this book is over/)).toBeTruthy();
  });

  it('names the Chapters that lose audio and sends nothing until the author confirms that list', async () => {
    const bodies = await steps(() => readiness({ ready: 1, readyText: 1, lose: lost }));
    const warning = (await screen.findByText(/Listeners would lose the audio of 3 chapters. Narrate them first/)).parentElement as HTMLElement;
    expect(within(warning).getByRole('link', { name: 'Chương 1' }).getAttribute('href')).toBe('/books/b1/chapters/c1');
    expect(warning.textContent).toContain('text changed');
    expect(warning.textContent).toContain('no audio');
    expect(warning.textContent).toContain('and 1 more');

    await userEvent.click(button());
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog.textContent).toContain('Chương 2');
    expect(document.activeElement).toBe(within(dialog).getByRole('button', { name: 'Cancel' }));
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(bodies).toEqual([]);

    await userEvent.click(button());
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Publish as text' }));
    await waitFor(() => expect(bodies).toEqual(['{"overwrite":false,"asText":"k1"}']));
  });

  it('asks again with the list as it is when it changed before the confirmation', async () => {
    let now = lost;
    await steps(
      () => readiness({ lose: now }),
      () => null,
      () => new Response(JSON.stringify({ error: 'changed list', code: 'confirm-text' }), { status: 409 }),
    );
    await userEvent.click(await screen.findByRole('button', { name: 'Publish' }));
    const dialog = await screen.findByRole('alertdialog');
    now = { count: 1, key: 'k2', chapters: [{ id: 'c3', title: 'Chương 3', reason: 'narrating' }] };
    await userEvent.click(within(dialog).getByRole('button', { name: 'Publish as text' }));
    expect(await screen.findByText(/have changed. Publish again to check the list/)).toBeTruthy();
    expect(await screen.findByRole('link', { name: 'Chương 3' })).toBeTruthy();
    expect(screen.getByText(/being narrated/)).toBeTruthy();
  });

  it('confirms audio that only Hosting knows about, with and without replacing', async () => {
    for (const replace of [true, false]) {
      const conflict = {
        id: 1, bookId: 'b1', state: 'conflict', replace, lose: { count: 1, key: 'h1', chapters: [lost.chapters[0]] },
        existing: { id: 'b1', title: 'Dế Mèn', publishedAt: '' },
      };
      let asked = false;
      const bodies = await steps(() => readiness({}), () => (asked ? conflict : null), () => {
        asked = true;
        return { started: true, job: 1 };
      });
      await userEvent.click(await screen.findByRole('button', { name: 'Publish' }));
      const dialog = await screen.findByRole('alertdialog');
      expect(dialog.textContent).toContain('Hosting has audio of 1 chapter that this publish does not');
      expect(dialog.textContent).toContain('Chương 1');
      expect(dialog.textContent?.includes('already published')).toBe(replace);
      bodies.length = 0;
      await userEvent.click(within(dialog).getByRole('button', { name: replace ? 'Replace' : 'Publish as text' }));
      await waitFor(() => expect(bodies).toEqual([replace ? '{"overwrite":true,"hostedAsText":"h1"}' : '{"overwrite":false,"hostedAsText":"h1"}']));
      cleanup();
    }
  });

  it('says to publish again when the Book changed during a publish', async () => {
    await steps(() => readiness({}), () => ({ bookId: 'b1', state: 'failed', code: 'changed', error: 'raw' }), () => new Response(JSON.stringify({ error: 'raw', code: 'changed' }), { status: 409 }));
    expect(await screen.findByText('The book changed while it was being published. Publish again.')).toBeTruthy();
    await userEvent.click(button());
    await waitFor(() => expect(screen.getAllByText('The book changed while it was being published. Publish again.')).toHaveLength(2));
  });

  const oldConflict = { state: 'conflict', replace: true, existing: { id: 'b1', title: 'Dế Mèn', publishedAt: '' } };

  it('asks one question at a time and forgets a cancelled Replace', async () => {
    let lose: object = { count: 0, chapters: [], key: '' };
    let last = job(oldConflict);
    const bodies = await steps(() => readiness({ lose }), () => last, () => {
      last = job({ ...oldConflict, id: 2 });
      return { started: true, job: 2 };
    });
    await userEvent.click(await screen.findByRole('button', { name: 'Publish' }));
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Cancel' }));

    lose = lost;
    bodies.length = 0;
    await userEvent.click(button());
    const dialog = await screen.findByRole('alertdialog'); // one only: a second would make this fail
    expect(dialog.textContent).toContain('Publish without this audio?');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Publish as text' }));
    await waitFor(() => expect(bodies).toEqual(['{"overwrite":false,"asText":"k1"}']));
  });

  it('closes the question of a job when the answer to it is refused', async () => {
    let starts = 0;
    await steps(() => readiness({}), () => (starts ? job(oldConflict) : null), () =>
      ++starts === 1 ? { started: true, job: 1 } : new Response(JSON.stringify({ error: 'changed list', code: 'confirm-text' }), { status: 409 })
    );
    await userEvent.click(await screen.findByRole('button', { name: 'Publish' }));
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Replace' }));
    expect(await screen.findByText(/have changed. Publish again to check the list/)).toBeTruthy();
    expect(screen.queryByRole('alertdialog')).toBeNull();
  });

  it('keeps an open question when the Book details change under it', async () => {
    let updatedAt = '1';
    routeFetch({
      ...base,
      '/api/studio/books/b1': () => ({ ...detail, updatedAt }),
      '/api/studio/books/b1/publish': none,
      '/api/studio/books/b1/publish/readiness': readiness({ lose: lost }),
      'PUT /api/studio/books/b1/chapters/c1/text': () => {
        updatedAt = '2';
        return { id: 'c1', title: 'Chương một', excluded: false, version: 'v2', paragraphs: [] };
      },
    });
    await app();
    const saver = openSaver('b1', { id: 'c1', title: 'Chương 1', excluded: false, version: 'v1', paragraphs: [{ kind: 'text', sentences: [{ id: 's1', text: 'Một.' }] }] } as never);
    saver.edit({ ...saver.draft, title: 'Chương một' });
    await userEvent.click(await screen.findByRole('button', { name: 'Publish' }));
    await screen.findByRole('alertdialog');
    // The Book is loaded again a moment after a save.
    await act(() => new Promise((done) => setTimeout(done, 2000)));
    expect(screen.getByRole('alertdialog')).toBeTruthy();
    resetSavers();
  });

  it('asks again after the audio was cleared', async () => {
    let cleared = false;
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': () => ({ ...none, state: cleared ? 'changed' : 'published' }),
      '/api/studio/books/b1/publish/readiness': () => readiness(cleared ? { ready: 0, readyText: 0, lose: lost } : {}),
      '/api/studio/books/b1/narration/storage': { audioChapters: 1, audioBytes: 10, cacheBytes: 0, chapters: {} },
      'DELETE /api/studio/books/b1/narration/audio': () => {
        cleared = true;
        return { chapters: 1, bytes: 10 };
      },
    });
    await app();
    expect(await screen.findByText('Published and up to date.')).toBeTruthy();
    await choose('Book actions', 'Clear audio');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Clear audio' }));
    expect(await screen.findByText(/this book changed since/)).toBeTruthy();
    expect(await screen.findByText(/Listeners would lose the audio of 3 chapters/)).toBeTruthy();
  });

  it('does not count the Introduction alone as audio of the Book', async () => {
    await steps(() => readiness({ included: 2, ready: 1, narratedText: 1, readyText: 0 }));
    expect(await screen.findByText(/No chapter of the text has audio yet/)).toBeTruthy();
    expect(screen.queryByText(/Audio for 1 of 2/)).toBeNull();
  });

  it('says how many Chapters are published as text only', async () => {
    routeFetch({
      ...base,
      '/api/studio/books/b1/publish': none,
      '/api/studio/books/b1/publish/readiness': readiness({ included: 1, ready: 1, textOnly: 2, narratedText: 1, readyText: 1 }),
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
      '/api/studio/books/b1/publish/readiness': readiness({ included: 1, ready: 1, textOnly: 2, narratedText: 0, readyText: 0 }),
    });
    await app();
    expect(await screen.findByText(/No chapter of the text is set to Narrate/)).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Publish' }) as HTMLButtonElement).disabled).toBe(true);
  });

  it.each([
    ['files', /needs 20,003 files and Hosting accepts at most 20,000/],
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
