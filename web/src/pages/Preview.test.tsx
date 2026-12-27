import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Route, Routes } from 'react-router-dom';
import { act, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { FakeAudio } from '../test/fakeAudio';
import { FakeEventSource } from '../test/fakeEventSource';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { selectText } from '../test/selectText';
import { choose, openMenu } from '../test/studio';
import { BookPage } from './BookPage';
import { ChapterPage } from './ChapterPage';
import { PreviewPage } from './PreviewPage';

const book = {
  id: 'b1', title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi', voice: 'v', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: 3, createdAt: '', updatedAt: '1',
  chapters: [
    { id: 'c0', title: 'Mục Lục', excluded: true, paragraphCount: 1, characterCount: 20 },
    { id: 'c1', title: 'Chương 1', excluded: false, paragraphCount: 1, characterCount: 40 },
    { id: 'c2', title: 'Chương 2', excluded: false, paragraphCount: 1, characterCount: 40 },
  ],
};
const text = (id: string, title: string, excluded = false) => ({
  id, title, excluded,
  paragraphs: [{ kind: 'text', sentences: [{ id: `${id}-s1`, text: 'Tôi đi học.' }, { id: `${id}-s2`, text: 'Trời mưa.' }] }],
});
const narrated = (state: 'ready' | 'stale') => ({
  state, durationSeconds: 8, parts: [{ index: 1, durationSeconds: 5 }, { index: 2, durationSeconds: 3 }],
  sentences: [{ id: 'c1-s1', start: 0, end: 4 }, { id: 'c1-s2', start: 5, end: 8 }],
});
const none = { state: 'none', durationSeconds: 0, parts: [], sentences: [] };

beforeEach(() => {
  localStorage.clear();
  activateLocale('en');
  FakeAudio.instances = [];
  vi.stubGlobal('Audio', FakeAudio);
  vi.stubGlobal('caches', undefined);
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => vi.unstubAllGlobals());

/** Selects in the Sentence and chooses "Listen from here". */
async function listenFrom(sentence: string) {
  selectText(screen.getByText(sentence));
  await userEvent.click(await screen.findByRole('button', { name: 'Listen from here' }));
}

function app(routes: Record<string, unknown>, route = '/books/b1/preview/c1') {
  const f = routeFetch({
    '/api/studio/books/b1': book,
    '/api/studio/books/b1/narration': { job: null, chapters: [] },
    '/api/studio/tts?lang=vi': { reachable: true, ffmpeg: true, voices: [] }, // the bottom panel's Narration tab asks for it
    '/api/studio/books/b1/chapters/c0': text('c0', 'Mục Lục', true),
    '/api/studio/books/b1/chapters/c1': text('c1', 'Chương 1'),
    '/api/studio/books/b1/chapters/c2': text('c2', 'Chương 2'),
    '/api/studio/books/b1/chapters/c0/preview': none,
    ...routes,
  });
  const view = renderWithProviders(
    <Routes>
      <Route path="books/:id" element={<BookPage />}>
        <Route path="chapters/:cid" element={<ChapterPage />} />
        <Route path="preview/:cid" element={<PreviewPage />} />
      </Route>
    </Routes>,
    route
  );
  return { f, view };
}

describe('Studio Preview', () => {
  it('plays the Studio audio, follows the Sentence and listens from a selected Sentence', async () => {
    app({ '/api/studio/books/b1/chapters/c1/preview': narrated('ready') });
    await screen.findByText('Tôi đi học.');
    await waitFor(() => expect((screen.getByRole('button', { name: 'Play' }) as HTMLButtonElement).disabled).toBe(false));
    expect(FakeAudio.last.src).toBe('/api/studio/books/b1/chapters/c1/audio/1');

    await userEvent.click(screen.getByRole('button', { name: 'Play' }));
    expect(FakeAudio.last.paused).toBe(false);
    act(() => FakeAudio.last.tick(1));
    await waitFor(() => expect(document.getElementById('s-c1-s1')?.getAttribute('data-active')).toBe('true'));
    expect(document.getElementById('s-c1-s2')?.getAttribute('data-active')).toBeNull();

    // A click on the text does nothing; there is no dictionary here.
    await userEvent.click(screen.getByText('Trời mưa.'));
    expect(FakeAudio.last.src).toBe('/api/studio/books/b1/chapters/c1/audio/1');
    selectText(screen.getByText('Trời mưa.'), 0, screen.getByText('Trời mưa.'), 4);
    expect(screen.queryByRole('button', { name: 'Look up' })).toBeNull();
    await listenFrom('Trời mưa.');
    expect(screen.queryByRole('toolbar', { name: 'Selected text' })).toBeNull();
    await waitFor(() => expect(FakeAudio.last.src).toBe('/api/studio/books/b1/chapters/c1/audio/2'));
    expect(screen.queryByText(/highlight may not match/)).toBeNull();
  });

  it('loads the new audio when the Chapter was narrated again', async () => {
    vi.stubGlobal('EventSource', FakeEventSource);
    let version = 'one';
    // The job looks the same before and after; only the audio is new.
    const narration = () => ({ job: null, chapters: [{ id: 'c1', state: 'ready', parts: 2, durationSeconds: 8, audioVersion: version }] });
    app({
      '/api/studio/books/b1/narration': narration,
      '/api/studio/books/b1/chapters/c1/preview': () => ({ ...narrated('ready'), audioVersion: version }),
    });
    await waitFor(() => expect(FakeAudio.last.src).toBe('/api/studio/books/b1/chapters/c1/audio/1?v=one'));
    version = 'two';
    act(() => FakeEventSource.last.emit({ seq: 1, kind: 'chapter-done', bookId: 'b1', chapterId: 'c1' }));
    await waitFor(() => expect(FakeAudio.last.src).toBe('/api/studio/books/b1/chapters/c1/audio/1?v=two'));
  });

  const previews = (f: ReturnType<typeof app>['f']) => f.mock.calls.filter((c) => String(c[0]).endsWith('/c1/preview')).length;
  const settle = () => act(async () => { await new Promise((r) => setTimeout(r, 50)); });
  const status = (audioVersion?: string, job: unknown = null) => ({ job, chapters: [{ id: 'c1', state: audioVersion ? 'ready' : 'none', parts: audioVersion ? 2 : 0, durationSeconds: 8, audioVersion }] });

  it.each([
    ['no job', null],
    ['a finished job', { bookId: 'b1', state: 'done', chunksDone: 1, chunksTotal: 1, plan: ['c1'], finished: ['c1'] }],
  ])('keeps the place when the narration status arrives late and reports the same audio, with %s', async (_, job) => {
    let answer: (r: Response) => void = () => {};
    const { f } = app({
      '/api/studio/books/b1/chapters/c1/preview': { ...narrated('ready'), audioVersion: 'one' },
      '/api/studio/books/b1/narration': () => 0,
    });
    const routed = f.getMockImplementation()!;
    const late = new Promise<Response>((r) => (answer = r));
    f.mockImplementation(async (input, init) => (String(input) === '/api/studio/books/b1/narration' ? (await late).clone() : routed(input, init)));
    await screen.findByText('Tôi đi học.');
    await waitFor(() => expect((screen.getByRole('button', { name: 'Play' }) as HTMLButtonElement).disabled).toBe(false));
    await settle();
    await listenFrom('Trời mưa.');
    await waitFor(() => expect(FakeAudio.last.src).toBe('/api/studio/books/b1/chapters/c1/audio/2?v=one'));
    act(() => FakeAudio.last.tick(2));
    const asked = previews(f);
    answer(new Response(JSON.stringify(status('one', job))));
    await settle();
    expect(previews(f)).toBe(asked);
    expect(FakeAudio.last.src).toBe('/api/studio/books/b1/chapters/c1/audio/2?v=one');
    expect(FakeAudio.last.currentTime).toBe(2);
    expect(FakeAudio.last.paused).toBe(false);
  });

  it('drops the player when the audio is cleared', async () => {
    vi.stubGlobal('EventSource', FakeEventSource);
    let version: string | undefined = 'one';
    app({
      '/api/studio/books/b1/narration': () => status(version),
      '/api/studio/books/b1/chapters/c1/preview': () => (version ? { ...narrated('ready'), audioVersion: version } : none),
    });
    await screen.findByRole('button', { name: 'Play' });
    version = undefined;
    act(() => FakeEventSource.last.emit({ seq: 1, kind: 'audio-cleared', bookId: 'b1' }));
    expect(await screen.findByText('This chapter has no audio yet.')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Play' })).toBeNull();
  });

  it('does not ask forever when the status and the Preview disagree', async () => {
    // A damaged timing file: the record exists, but the Preview answers without audio.
    const { f } = app({ '/api/studio/books/b1/narration': status('one'), '/api/studio/books/b1/chapters/c1/preview': none });
    await screen.findByText('This chapter has no audio yet.');
    await settle();
    const asked = previews(f);
    await settle();
    expect(previews(f)).toBe(asked);
    expect(asked).toBeLessThanOrEqual(3); // on mount, when the Book is loaded, and once for the other version
  });

  it('shows text and a note when the Chapter has no audio', async () => {
    app({ '/api/studio/books/b1/chapters/c1/preview': none });
    expect(await screen.findByText('This chapter has no audio yet.')).toBeTruthy();
    expect(screen.getByText('Audio later')).toBeTruthy();
    expect(screen.getByText('Tôi đi học.')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Play' })).toBeNull();
    // Without audio there is no menu.
    selectText(screen.getByText('Tôi đi học.'));
    expect(screen.queryByRole('toolbar', { name: 'Selected text' })).toBeNull();
  });

  it('previews audio of an earlier voice, which is published', async () => {
    app({ '/api/studio/books/b1/chapters/c1/preview': narrated('stale') });
    expect(await screen.findByText(/earlier voice or speed/)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Play' })).toBeTruthy();
    expect(screen.queryByText('Audio later')).toBeNull();
  });

  it('marks a Chapter whose text changed "Audio later" and offers no player', async () => {
    app({ '/api/studio/books/b1/chapters/c1/preview': { ...narrated('stale'), textChanged: true } });
    expect(await screen.findByText('Audio later')).toBeTruthy();
    expect(screen.getByText(/the audio is not published/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Play' })).toBeNull();
  });

  it('marks an left out Chapter and offers no player', async () => {
    app({}, '/books/b1/preview/c0');
    expect(await screen.findByText('Leave out: this chapter is not published.')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Play' })).toBeNull();
  });

  it('does not play an left out Chapter even when it still has narration', async () => {
    app({ '/api/studio/books/b1/chapters/c0/preview': { ...narrated('ready'), sentences: [{ id: 'c0-s1', start: 0, end: 4 }] } }, '/books/b1/preview/c0');
    await screen.findByText('Leave out: this chapter is not published.');
    selectText(screen.getByText('Tôi đi học.'));
    expect(screen.queryByRole('toolbar', { name: 'Selected text' })).toBeNull();
    expect(FakeAudio.instances.every((a) => a.paused && a.src === '')).toBe(true);
    expect(screen.queryByRole('button', { name: 'Play' })).toBeNull();
  });

  it('moves between included Chapters only and links back to the editor', async () => {
    app({ '/api/studio/books/b1/chapters/c1/preview': narrated('ready'), '/api/studio/books/b1/chapters/c2/preview': none });
    await screen.findByText('Tôi đi học.');
    expect(screen.queryByRole('link', { name: /Previous chapter/ })).toBeNull(); // Mục Lục is excluded
    expect((screen.getByRole('link', { name: 'Edit' }) as HTMLAnchorElement).getAttribute('href')).toBe('/books/b1/chapters/c1');
    await userEvent.click(screen.getByRole('link', { name: /Next chapter/ }));
    expect(await screen.findByText('This chapter has no audio yet.')).toBeTruthy();
    expect(screen.getByRole('link', { name: /Previous chapter/ })).toBeTruthy();
    expect(screen.queryByRole('link', { name: /Next chapter/ })).toBeNull();
  });

  it('reports a failed load', async () => {
    app({ '/api/studio/books/b1/chapters/c1/preview': () => new Response(JSON.stringify({ error: 'boom' }), { status: 500 }) });
    expect((await screen.findByRole('alert')).textContent).toContain('boom');
  });

  it('is reachable from the Book menu and from the Chapter menu', async () => {
    app({ '/api/studio/books/b1/chapters/c1/preview': none }, '/books/b1/chapters/c1');
    expect(await screen.findByText(/Tôi đi học\./)).toBeTruthy(); // the Chapter editor is loaded
    expect((await openMenu('Chapter actions')).getByRole('menuitem', { name: 'Preview' })).toBeTruthy();
    await userEvent.keyboard('{Escape}');
    await choose('Book actions', 'Preview');
    expect(await screen.findByRole('tab', { name: /^Preview:\s*Chương 1$/ })).toBeTruthy();
  });
});
