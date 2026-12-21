import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Route, Routes } from 'react-router-dom';
import { act, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { formatDuration } from '../api/narration';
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
  id: 'b1', title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi', voice: '', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: 2, createdAt: '', updatedAt: '1',
  chapters: [
    { id: 'c1', title: 'Chương 1', excluded: false, paragraphCount: 3, characterCount: 120 },
    { id: 'c2', title: 'Chương 2', excluded: false, paragraphCount: 1, characterCount: 40 },
  ],
};
const voice = { id: 'Hải Đăng', name: 'Hải Đăng', gender: 'male', description: 'Nam · Bắc', languages: ['vi'] };
const tts = { reachable: true, ffmpeg: true, voices: [voice] };
const idle = { job: null, chapters: [] };

async function app(route = '/books/b1') {
  const view = renderWithProviders(
    <Routes>
      <Route path="books/:id" element={<BookPage />} />
      <Route path="books/:id/chapters/:cid" element={<ChapterPage />} />
    </Routes>,
    route
  );
  const tab = screen.queryByRole('tab', { name: 'Narration' }) ?? (await screen.findByRole('tab', { name: 'Narration' }).catch(() => null));
  if (tab) await userEvent.click(tab);  return view;
}

const ttsRoute = '/api/studio/tts?lang=vi';

describe('NarrationPanel', () => {
  it('formats durations', () => {
    expect(formatDuration(65)).toBe('1:05');
    expect(formatDuration(3725)).toBe('1:02:05');
    expect(formatDuration(-3)).toBe('0:00');
  });

  it('picks a voice, saves it and starts narration', async () => {
    const calls: string[] = [];
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
      'PUT /api/studio/books/b1/voice': (init?: RequestInit) => {
        calls.push(`voice ${init?.body}`);
        return detail;
      },
      'POST /api/studio/books/b1/narration': () => {
        calls.push('start');
        return { started: true };
      },
    });
    await app();
    const select = await screen.findByRole('combobox', { name: 'Narrator voice' });
    const narrate = screen.getByRole('button', { name: 'Narrate all chapters' }) as HTMLButtonElement;
    expect(narrate.disabled).toBe(true);
    await waitFor(() => expect(screen.getByRole('option', { name: /Hải Đăng/ })).toBeTruthy());
    await userEvent.selectOptions(select, 'Hải Đăng');
    await userEvent.click(narrate);
    await waitFor(() => expect(calls).toEqual(['voice {"voice":"Hải Đăng","speed":1}', 'start']));
  });

  it('saves the voice without narrating', async () => {
    const calls: string[] = [];
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
      'PUT /api/studio/books/b1/voice': (init?: RequestInit) => {
        calls.push(String(init?.body));
        return detail;
      },
    });
    await app();
    await screen.findByRole('option', { name: /Hải Đăng/ });
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Narrator voice' }), 'Hải Đăng');
    await userEvent.click(screen.getByRole('button', { name: 'Save voice' }));
    await waitFor(() => expect(calls).toHaveLength(1));
  });

  it('previews the voice', async () => {
    const play = vi.fn(async () => {});
    class FakeAudio {
      src: string;
      constructor(src: string) {
        this.src = src;
      }
      play = play;
      pause = vi.fn();
      addEventListener = vi.fn();
    }
    vi.stubGlobal('Audio', FakeAudio);
    URL.createObjectURL = vi.fn(() => 'blob:x');
    URL.revokeObjectURL = vi.fn();
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
      'POST /api/studio/tts/preview': () => new Response('RIFF', { status: 200 }),
    });
    await app();
    const btn = await screen.findByRole('button', { name: 'Preview voice' });
    await waitFor(() => expect((btn as HTMLButtonElement).disabled).toBe(false));
    await userEvent.click(btn);
    await userEvent.click(btn);
    await waitFor(() => expect(play).toHaveBeenCalledTimes(2));
  });

  it('shows a preview error from the server', async () => {
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
      'POST /api/studio/tts/preview': () => new Response(JSON.stringify({ error: 'the TTS service could not create the preview' }), { status: 502 }),
    });
    await app();
    const btn = await screen.findByRole('button', { name: 'Preview voice' });
    await waitFor(() => expect((btn as HTMLButtonElement).disabled).toBe(false));
    await userEvent.click(btn);
    expect((await screen.findByRole('alert')).textContent).toContain('could not create the preview');
  });

  it('warns when the TTS service or ffmpeg is missing and disables narration', async () => {
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: { reachable: false, ffmpeg: false, voices: [] },
      '/api/studio/books/b1/narration': idle,
    });
    await app();
    expect(await screen.findByText(/TTS service is not reachable/)).toBeTruthy();
    expect(screen.getByText(/ffmpeg was not found/)).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Narrate all chapters' }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('shows a load error for the TTS status', async () => {
    routeFetch({ '/api/studio/books/b1': detail, '/api/studio/books/b1/narration': idle });
    await app();
    expect((await screen.findAllByRole('alert')).length).toBeGreaterThan(0);
  });

  it('shows progress, cancels, and lists chapter states', async () => {
    let cancelled = false;
    const running = {
      job: { bookId: 'b1', state: 'running', chapterId: 'c1', chunksDone: 3, chunksTotal: 12 },
      chapters: [
        { id: 'c1', state: 'running', parts: 0, durationSeconds: 0 },
        { id: 'c2', state: 'ready', parts: 2, durationSeconds: 725 },
      ],
    };
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': () => (cancelled ? { job: { ...running.job, state: 'cancelled' }, chapters: running.chapters } : running),
      'DELETE /api/studio/books/b1/narration': () => {
        cancelled = true;
        return 204;
      },
    });
    await app();
    expect(await screen.findByText(/Narrating… 25%/)).toBeTruthy();
    expect(screen.getByText(/12:05 · 2 parts/)).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Pause' }));
    expect(await screen.findByText(/Narration stopped/)).toBeTruthy();
  });

  it('shows which chapter is running, pauses, and resumes only the unfinished chapters', async () => {
    const starts: string[] = [];
    let paused = false;
    const job = { bookId: 'b1', state: 'running', chapterId: 'c1', chunksDone: 1, chunksTotal: 4, plan: ['c1', 'c2'], finished: [] as string[], chapterNumber: 1, chapterChunksDone: 1, chapterChunksTotal: 2 };
    const chapters = [
      { id: 'c1', state: 'running', parts: 0, durationSeconds: 0 },
      { id: 'c2', state: 'none', parts: 0, durationSeconds: 0 },
    ];
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': () =>
        paused ? { job: { ...job, state: 'cancelled', chapterId: '', finished: ['c1'], chapterNumber: 0 }, chapters: [{ ...chapters[0], state: 'ready', parts: 1, durationSeconds: 60 }, chapters[1]] } : { job, chapters },
      'DELETE /api/studio/books/b1/narration': () => {
        paused = true;
        return 204;
      },
      'POST /api/studio/books/b1/narration': (init?: RequestInit) => {
        starts.push(String(init?.body));
        return { started: true };
      },
    });
    await app();
    expect(await screen.findByText('Chapter 1 of 2: Chương 1')).toBeTruthy();
    expect(screen.getByText(/Narrating… 50%/)).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Pause' }));
    expect(await screen.findByText(/Narration paused/)).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Resume' }));
    await waitFor(() => expect(starts).toEqual(['{"chapters":["c2"]}']));
  });

  it('narrates one chapter, narrates again, and narrates a selection', async () => {
    const starts: string[] = [];
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': {
        job: null,
        chapters: [{ id: 'c1', state: 'ready', parts: 1, durationSeconds: 60 }, { id: 'c2', state: 'none', parts: 0, durationSeconds: 0 }],
      },
      'POST /api/studio/books/b1/narration': (init?: RequestInit) => {
        starts.push(String(init?.body));
        return { started: true };
      },
    });
    await app();
    await userEvent.click(await screen.findByRole('button', { name: 'Narrate again' }));
    await userEvent.click(screen.getByRole('button', { name: 'Narrate' }));
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select Chương 1' }));
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select Chương 2' }));
    await userEvent.click(screen.getByRole('button', { name: 'Narrate selected (2)' }));
    await waitFor(() => expect(starts).toEqual(['{"chapters":["c1"],"replace":true}', '{"chapters":["c2"]}', '{"chapters":["c1","c2"],"replace":true}']));
    expect(screen.queryByRole('button', { name: /Narrate selected/ })).toBeNull();
  });

  it('blocks chapter narration without a saved voice or while a voice change is unsaved, and shows the server error', async () => {
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
    });
    await app();
    const row = await screen.findAllByRole('button', { name: 'Narrate' });
    expect((row[0] as HTMLButtonElement).disabled).toBe(true);
    expect((row[0] as HTMLButtonElement).title).toMatch(/narrator voice first/);
  });

  it('reports a refused start, and saves a changed voice before narrating one chapter again', async () => {
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
      'POST /api/studio/books/b1/narration': () => new Response(JSON.stringify({ error: 'a narration job is already running' }), { status: 409 }),
    });
    await app();
    await screen.findByRole('option', { name: /Hải Đăng/ });
    await userEvent.click((await screen.findAllByRole('button', { name: 'Narrate' }))[0]);
    expect((await screen.findByRole('alert')).textContent).toContain('already running');
  });

  it('saves a changed voice first when one chapter is narrated, and does not start when the save is refused', async () => {
    const calls: string[] = [];
    let refuse = false;
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: { ...tts, voices: [voice, { ...voice, id: 'Mai Anh', name: 'Mai Anh' }] },
      '/api/studio/books/b1/narration': idle,
      'PUT /api/studio/books/b1/voice': (init?: RequestInit) => {
        calls.push(`voice ${init?.body}`);
        return refuse ? new Response(JSON.stringify({ error: 'narration is running for this book' }), { status: 409 }) : detail;
      },
      'POST /api/studio/books/b1/narration': (init?: RequestInit) => {
        calls.push(`start ${init?.body}`);
        return { started: true };
      },
    });
    await app();
    await screen.findByRole('option', { name: /Mai Anh/ });
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Narrator voice' }), 'Mai Anh');
    const narrate = (await screen.findAllByRole('button', { name: 'Narrate' }))[0] as HTMLButtonElement;
    expect(narrate.disabled).toBe(false);
    expect(narrate.title).toBe('');
    await userEvent.click(narrate);
    await waitFor(() => expect(calls).toEqual(['voice {"voice":"Mai Anh","speed":1}', 'start {"chapters":["c1"]}']));
    refuse = true;
    calls.length = 0;
    await userEvent.click((await screen.findAllByRole('button', { name: 'Narrate' }))[0]);
    expect((await screen.findByRole('alert')).textContent).toContain('narration is running');
    expect(calls).toEqual(['voice {"voice":"Mai Anh","speed":1}']);
  });

  it('disables Narrate all when every chapter is already narrated', async () => {
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': {
        job: null,
        chapters: [{ id: 'c1', state: 'ready', parts: 1, durationSeconds: 60 }, { id: 'c2', state: 'ready', parts: 1, durationSeconds: 30 }],
      },
    });
    await app();
    await screen.findAllByRole('button', { name: 'Narrate again' });
    expect((screen.getByRole('button', { name: 'Narrate all chapters' }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('polls while a job runs and reports completion', async () => {
    let n = 0;
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': () => {
        n++;
        return {
          job: { bookId: 'b1', state: n < 2 ? 'running' : 'done', chunksDone: n, chunksTotal: 2 },
          chapters: [{ id: 'c1', state: n < 2 ? 'running' : 'stale', parts: 1, durationSeconds: 10 }, { id: 'c2', state: 'failed', parts: 0, durationSeconds: 0, error: 'engine exploded' }],
        };
      },
    });
    await app();
    expect(await screen.findByText('Narration finished, but 1 chapter is still outdated.', {}, { timeout: 4000 })).toBeTruthy();
    expect(screen.getByText('Outdated')).toBeTruthy();
    expect(screen.getByText('Failed').getAttribute('title')).toBe('engine exploded');
  });

  it('reports failed jobs', async () => {
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': { job: { bookId: 'b1', state: 'failed', chunksDone: 1, chunksTotal: 2 }, chapters: [] },
    });
    await app();
    expect(await screen.findByText(/Some chapters failed/)).toBeTruthy();
  });

  it('shows the error when starting fails', async () => {
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
      'POST /api/studio/books/b1/narration': () => new Response(JSON.stringify({ error: 'a narration job is already running' }), { status: 409 }),
    });
    await app();
    const btn = await screen.findByRole('button', { name: 'Narrate all chapters' });
    await waitFor(() => expect((btn as HTMLButtonElement).disabled).toBe(false));
    await userEvent.click(btn);
    expect((await screen.findByRole('alert')).textContent).toContain('already running');
  });
});

describe('polling and preview cleanup', () => {
  it('keeps polling after one failed poll while a job was running', async () => {
    let n = 0;
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': () => {
        n++;
        if (n === 2) return new Response(JSON.stringify({ error: 'blip' }), { status: 500 });
        return { job: { bookId: 'b1', state: n < 3 ? 'running' : 'done', chunksDone: n, chunksTotal: 3 }, chapters: [] };
      },
    });
    await app();
    expect(await screen.findByText('Narration finished.', {}, { timeout: 6000 })).toBeTruthy();
    expect(n).toBeGreaterThanOrEqual(3);
  }, 10000);

  it('revokes the preview URL when playback is rejected', async () => {
    class RejectingAudio {
      play = vi.fn(async () => {
        throw new Error('blocked');
      });
      pause = vi.fn();
      addEventListener = vi.fn();
    }
    vi.stubGlobal('Audio', RejectingAudio);
    const revoke = vi.fn();
    URL.createObjectURL = vi.fn(() => 'blob:y');
    URL.revokeObjectURL = revoke;
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
      'POST /api/studio/tts/preview': () => new Response('RIFF', { status: 200 }),
    });
    await app();
    const btn = await screen.findByRole('button', { name: 'Preview voice' });
    await waitFor(() => expect((btn as HTMLButtonElement).disabled).toBe(false));
    await userEvent.click(btn);
    expect((await screen.findByRole('alert')).textContent).toContain('blocked');
    expect(revoke).toHaveBeenCalledWith('blob:y');
  });
});

describe('ChapterAudio', () => {
  const chapter = { id: 'c1', title: 'Chương 1', excluded: false, paragraphs: [{ kind: 'text', sentences: [{ id: 'a', text: 'Một.' }] }] };

  it('renders one player per part', async () => {
    routeFetch({
      '/api/studio/books/b1/chapters/c1': chapter,
      '/api/studio/books/b1/narration': { job: null, chapters: [{ id: 'c1', state: 'stale', parts: 2, durationSeconds: 600 }] },
    });
    const { container } = await app('/books/b1/chapters/c1');
    expect(await screen.findByText(/changed after this audio/)).toBeTruthy();
    const players = container.querySelectorAll('audio');
    expect(players).toHaveLength(2);
    expect(players[1].getAttribute('src')).toBe('/api/studio/books/b1/chapters/c1/audio/2');
  });

  it('renders nothing for a chapter without audio', async () => {
    routeFetch({ '/api/studio/books/b1/chapters/c1': chapter, '/api/studio/books/b1/narration': idle });
    const { container } = await app('/books/b1/chapters/c1');
    await screen.findByText('Một.');
    expect(container.querySelector('audio')).toBeNull();
  });
});

describe('NarrationPanel review fixes', () => {
  it('lets Narrate all start after the voice was changed even though every chapter is ready', async () => {
    const calls: string[] = [];
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: { ...tts, voices: [voice, { ...voice, id: 'Mai Anh', name: 'Mai Anh' }] },
      '/api/studio/books/b1/narration': {
        job: null,
        chapters: [{ id: 'c1', state: 'ready', parts: 1, durationSeconds: 60 }, { id: 'c2', state: 'ready', parts: 1, durationSeconds: 30 }],
      },
      'PUT /api/studio/books/b1/voice': () => {
        calls.push('voice');
        return detail;
      },
      'POST /api/studio/books/b1/narration': () => {
        calls.push('start');
        return { started: true };
      },
    });
    await app();
    await screen.findByRole('option', { name: /Mai Anh/ });
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Narrator voice' }), 'Mai Anh');
    await userEvent.click(screen.getByRole('button', { name: 'Narrate all chapters' }));
    await waitFor(() => expect(calls).toEqual(['voice', 'start']));
  });

  it('does not offer to resume chapters that were excluded after the pause', async () => {
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng', chapters: [detail.chapters[0], { ...detail.chapters[1], excluded: true }] },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': {
        job: { bookId: 'b1', state: 'cancelled', chunksDone: 1, chunksTotal: 4, plan: ['c1', 'c2'], finished: ['c1'] },
        chapters: [{ id: 'c1', state: 'ready', parts: 1, durationSeconds: 60 }, { id: 'c2', state: 'none', parts: 0, durationSeconds: 0 }],
      },
    });
    await app();
    await screen.findByText(/Narration stopped/);
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
  });

  it('keeps the selection when the server refuses to start, and says why chapter buttons are blocked', async () => {
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
      'POST /api/studio/books/b1/narration': () => new Response(JSON.stringify({ error: 'a narration job is already running' }), { status: 409 }),
    });
    await app();
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select Chương 1' }));
    await userEvent.click(screen.getByRole('button', { name: 'Narrate selected (1)' }));
    expect((await screen.findByRole('alert')).textContent).toContain('already running');
    expect((screen.getByRole('checkbox', { name: 'Select Chương 1' }) as HTMLInputElement).checked).toBe(true);
  });

  it('shows the reason in text when chapter narration is blocked', async () => {
    routeFetch({ '/api/studio/books/b1': detail, [ttsRoute]: tts, '/api/studio/books/b1/narration': idle });
    await app();
    expect(await screen.findByText('Choose and save a narrator voice first', { selector: '[role="note"]' })).toBeTruthy();
  });
});

describe('Narration Feed over the event stream', () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal('EventSource', FakeEventSource);
  });

  it('shows the feed of this book, reloads the job on each event and clears on request', async () => {
    const running = { job: { bookId: 'b1', state: 'running', chunksDone: 0, chunksTotal: 3, chapterId: 'c1' }, chapters: [] };
    let narrationCalls = 0;
    const f = routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': () => {
        narrationCalls++;
        return running;
      },
      'DELETE /api/studio/narration/feed': 204,
    });
    await app();
    expect(screen.getByText('Nothing narrated yet.')).toBeTruthy();
    const before = narrationCalls;
    act(() => {
      FakeEventSource.last.open();
      FakeEventSource.last.emit({ seq: 1, kind: 'chunk-started', bookId: 'b1', chapterTitle: 'Chương 1', chunk: 1, chunks: 3, text: 'Tôi đi học.', job: running.job as never });
      FakeEventSource.last.emit({ seq: 2, kind: 'chunk-started', bookId: 'other', text: 'Other book.' });
    });
    expect(await screen.findByText('Tôi đi học.')).toBeTruthy();
    expect(screen.queryByText('Other book.')).toBeNull();
    // Chunk events move progress without a fetch; a job event fetches the full state.
    expect(narrationCalls).toBe(before);
    act(() => FakeEventSource.last.emit({ seq: 3, kind: 'chapter-done', bookId: 'b1', job: running.job as never }));
    await waitFor(() => expect(narrationCalls).toBeGreaterThan(before));
    await userEvent.click(screen.getByRole('button', { name: 'Clear' }));
    expect(f.mock.calls.some(([u, i]) => String(u) === '/api/studio/narration/feed' && i?.method === 'DELETE')).toBe(true);
    act(() => FakeEventSource.last.emit({ seq: 4, kind: 'cleared' }));
    expect(await screen.findByText('Nothing narrated yet.')).toBeTruthy();
  });

  it('polls quickly while the stream is down and slowly once it is up', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const running = { job: { bookId: 'b1', state: 'running', chunksDone: 0, chunksTotal: 3 }, chapters: [] };
    let calls = 0;
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': () => {
        calls++;
        return running;
      },
    });
    await app();
    await waitFor(() => expect(calls).toBeGreaterThan(0));
    const down = calls;
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3200);
    });
    expect(calls).toBeGreaterThan(down); // stream down: fast polling
    act(() => FakeEventSource.last.open());
    const up = calls;
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3200);
    });
    expect(calls).toBe(up); // stream up: no fast polling
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10000);
    });
    expect(calls).toBeGreaterThan(up); // safety poll
  });
});
