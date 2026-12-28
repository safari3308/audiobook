import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { formatDuration } from '../api/narration';
import { FakeAudio } from '../test/fakeAudio';
import { routeFetch } from '../test/helpers';
import { FakeEventSource } from '../test/fakeEventSource';
import { choose, openMenu, openVoice, renderStudio } from '../test/studio';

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

/** Opens the Book with the bottom panel open on Narration, where the job line and the feed are. */
async function app(route = '/books/b1') {
  localStorage.setItem('audiobook.studio.layout.b1', JSON.stringify({ panel: { open: true, tab: 'narration' } }));
  const view = renderStudio(route);
  await screen.findByRole('button', { name: 'Book actions' });
  return view;
}
/** The one primary button of the Book action bar. */
const primary = (name: string) => screen.findByRole('button', { name });
const off = (b: HTMLElement) => b.getAttribute('aria-disabled') === 'true';
const why = (b: HTMLElement) => document.getElementById(b.getAttribute('aria-describedby') ?? '')?.textContent;

const ttsRoute = '/api/studio/tts?lang=vi';
/** Whether narration was asked for. Other POSTs do not count: the page scans the chapters by itself a little later. */
const narrationStarted = (f: ReturnType<typeof routeFetch>) => f.mock.calls.some(([u, i]) => i?.method === 'POST' && String(u).endsWith('/narration'));

describe('NarrationPanel', () => {
  it('formats durations', () => {
    expect(formatDuration(65)).toBe('1:05');
    expect(formatDuration(3725)).toBe('1:02:05');
    expect(formatDuration(-3)).toBe('0:00');
  });

  it('asks for a voice first, saves it and then narrates', async () => {
    const calls: string[] = [];
    let saved = '';
    routeFetch({
      '/api/studio/books/b1': () => ({ ...detail, voice: saved }),
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
      'PUT /api/studio/books/b1/voice': (init?: RequestInit) => {
        calls.push(`voice ${init?.body}`);
        saved = 'Hải Đăng';
        return detail;
      },
      'POST /api/studio/books/b1/narration': (init?: RequestInit) => {
        calls.push(`start ${init?.body}`);
        return { started: true };
      },
    });
    await app();
    await userEvent.click(await primary('Choose a voice'));
    const popover = within(screen.getByRole('dialog', { name: 'Narrator voice' }));
    expect(popover.getByRole('button', { name: 'Save' }).getAttribute('aria-disabled')).toBe('true'); // nothing chosen
    await userEvent.click(await popover.findByRole('option', { name: /Hải Đăng/ }));
    await userEvent.click(popover.getByRole('button', { name: 'Save' }));
    const narrate = await primary('Narrate remaining');
    expect(screen.queryByRole('dialog')).toBeNull(); // saving closes the popover
    expect(screen.getByRole('button', { name: /^Narrator voice/ }).textContent).toContain('Hải Đăng· 1.00×');
    await userEvent.click(narrate);
    await waitFor(() => expect(calls).toEqual(['voice {"voice":"Hải Đăng","speed":1,"voiceName":"Hải Đăng"}', 'start {"chapters":[]}']));
  });

  it('asks to choose again when the saved voice has no engine part', async () => {
    const calls: string[] = [];
    const renamed = { ...voice, id: 'vieneu:Hải Đăng' };
    const fetched = routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: { ...tts, voices: [renamed] },
      '/api/studio/books/b1/narration': idle,
      'PUT /api/studio/books/b1/voice': (init?: RequestInit) => {
        calls.push(String(init?.body));
        return detail;
      },
    });
    await app();
    await userEvent.click(await primary('Choose a voice'));
    expect(screen.getByText('The voice of this book is not available now. Choose another voice.')).toBeTruthy();
    const popover = within(screen.getByRole('dialog', { name: 'Narrator voice' }));
    // The saved voice stays chosen until the author picks another: nothing is taken in its place.
    const [gone, offered] = await within(popover.getByRole('listbox')).findAllByRole('option');
    expect(gone.textContent).toContain('Not available now');
    expect(gone.getAttribute('aria-selected')).toBe('true');
    expect(offered.getAttribute('aria-selected')).toBe('false');
    expect(calls).toEqual([]);
    await userEvent.click(offered);
    await userEvent.click(popover.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(calls).toEqual(['{"voice":"vieneu:Hải Đăng","speed":1,"voiceName":"Hải Đăng"}']));
    expect(narrationStarted(fetched)).toBe(false);
  });

  it('saves a new speed without narrating, and drops an unsaved choice when the popover closes', async () => {
    const calls: string[] = [];
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
      'PUT /api/studio/books/b1/voice': (init?: RequestInit) => {
        calls.push(String(init?.body));
        return detail;
      },
    });
    await app();
    let popover = await openVoice();
    fireEvent.change(popover.getByRole('slider', { name: 'Speed' }), { target: { value: '1.2' } });
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: /^Narrator voice/ }));
    popover = await openVoice();
    expect((popover.getByRole('slider', { name: 'Speed' }) as HTMLInputElement).value).toBe('1');
    fireEvent.change(popover.getByRole('slider', { name: 'Speed' }), { target: { value: '1.2' } });
    await userEvent.click(popover.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(calls).toEqual(['{"voice":"Hải Đăng","speed":1.2,"voiceName":"Hải Đăng"}']));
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
    const btn = (await openVoice()).getByRole('button', { name: 'Preview voice' });
    await waitFor(() => expect(btn.getAttribute('aria-disabled')).toBe('false'));
    await userEvent.click(btn);
    // The button ignores clicks until the first sample is done.
    await waitFor(() => expect(btn.getAttribute('aria-disabled')).toBe('false'));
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
    const btn = (await openVoice()).getByRole('button', { name: 'Preview voice' });
    await waitFor(() => expect(btn.getAttribute('aria-disabled')).toBe('false'));
    await userEvent.click(btn);
    expect((await screen.findByRole('alert')).textContent).toContain('could not create the preview');
  });

  it('keeps the focus while a sample is made, and Escape then closes only the popover', async () => {
    let answer: (r: Response) => void = () => {};
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
      'POST /api/studio/tts/preview': () => new Promise<Response>((r) => (answer = r)),
    });
    await app();
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select Chương 1' }));
    const btn = (await openVoice()).getByRole('button', { name: 'Preview voice' });
    await waitFor(() => expect(btn.getAttribute('aria-disabled')).toBe('false'));
    btn.focus();
    await userEvent.keyboard('{Enter}');
    expect(btn.getAttribute('aria-disabled')).toBe('true');
    expect(document.activeElement).toBe(btn);
    // Even when the focus is on the page, the popover is what Escape closes.
    btn.blur();
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('dialog', { name: 'Narrator voice' })).toBeNull();
    expect(screen.getByText('1 selected')).toBeTruthy();
    answer(new Response('RIFF', { status: 200 }));
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByText('1 selected')).toBeNull();
  });

  it('warns when the TTS service or ffmpeg is missing and disables narration', async () => {
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: { reachable: false, ffmpeg: false, voices: [] },
      '/api/studio/books/b1/narration': idle,
    });
    const { unmount } = await app();
    expect((await screen.findByText(/TTS service is not reachable/)).className).not.toContain('sr-only');
    const narrate = await primary('Narrate remaining');
    expect(off(narrate)).toBe(true);
    expect(why(narrate)).toContain('not reachable');
    unmount();
    routeFetch({ '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' }, [ttsRoute]: { ...tts, ffmpeg: false }, '/api/studio/books/b1/narration': idle });
    await app();
    expect(await screen.findByText(/ffmpeg was not found/)).toBeTruthy();
    expect(off(await primary('Narrate remaining'))).toBe(true);
  });

  it('shows a load error for the TTS status', async () => {
    routeFetch({ '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' }, '/api/studio/books/b1/narration': idle });
    await app();
    await waitFor(() => expect(document.getElementById('narrate-reason')?.textContent).toBe('not found'));
    expect(off(await primary('Narrate remaining'))).toBe(true);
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
    expect(screen.getByText('12:05')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Pause' }));
    expect(await screen.findByText(/Narration stopped/, { selector: 'p' })).toBeTruthy();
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
    expect(within(screen.getByRole('list', { name: 'Chapters' })).getByText('50%')).toBeTruthy(); // of this chapter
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
    await waitFor(async () => expect(off(await primary('Narrate remaining'))).toBe(false));
    await choose('Actions for Chương 1', 'Narrate again');
    await waitFor(() => expect(starts).toHaveLength(1));
    await waitFor(async () => expect(off(await primary('Narrate remaining'))).toBe(false));
    await choose('Actions for Chương 2', 'Narrate');
    await waitFor(() => expect(starts).toHaveLength(2));
    await waitFor(async () => expect(off(await primary('Narrate remaining'))).toBe(false));
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select Chương 1' }));
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select Chương 2' }));
    expect(screen.getByText('2 selected')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Narrate again' }));
    await waitFor(() => expect(starts).toEqual(['{"chapters":["c1"],"replace":true}', '{"chapters":["c2"]}', '{"chapters":["c1","c2"],"replace":true}']));
    await waitFor(() => expect(screen.queryByText('2 selected')).toBeNull());
  });

  it('makes passages anew only for up-to-date audio: a failed or outdated chapter keeps what is finished', async () => {
    const starts: string[] = [];
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng', chapters: ['c1', 'c2', 'c3'].map((id, i) => ({ ...detail.chapters[0], id, title: `Chương ${i + 1}` })) },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': {
        job: null,
        chapters: [
          { id: 'c1', state: 'failed', parts: 1, durationSeconds: 60, error: 'x' },
          { id: 'c2', state: 'stale', parts: 1, durationSeconds: 60 },
          { id: 'c3', state: 'ready', parts: 1, durationSeconds: 60 },
        ],
      },
      'POST /api/studio/books/b1/narration': (init?: RequestInit) => {
        starts.push(String(init?.body));
        return { started: true };
      },
    });
    await app();
    const ready = () => waitFor(async () => expect(off(await primary('Narrate remaining'))).toBe(false));
    await ready();
    await choose('Actions for Chương 1', 'Narrate again');
    await ready();
    for (const n of [1, 2]) await userEvent.click(screen.getByRole('checkbox', { name: `Select Chương ${n}` }));
    await userEvent.click(screen.getByRole('button', { name: 'Narrate again' }));
    await waitFor(() => expect(screen.queryByText('2 selected')).toBeNull());
    await ready();
    for (const n of [2, 3]) await userEvent.click(screen.getByRole('checkbox', { name: `Select Chương ${n}` }));
    await userEvent.click(screen.getByRole('button', { name: 'Narrate again' }));
    await waitFor(() => expect(starts).toEqual(['{"chapters":["c1"]}', '{"chapters":["c1","c2"]}', '{"chapters":["c2","c3"],"replace":true}']));
  });

  it('narrates exactly the outdated included chapters, from the Book menu and from the Outdated filter', async () => {
    const starts: string[] = [];
    let done = false;
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng', chapters: ['c1', 'c2', 'c3', 'c4'].map((id, i) => ({ ...detail.chapters[0], id, title: `Chương ${i + 1}`, excluded: id === 'c4' })) },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': () => ({
        job: null,
        chapters: ['stale', 'none', 'stale', 'stale'].map((s, i) => ({ id: `c${i + 1}`, state: done && s === 'stale' ? 'ready' : s, parts: s === 'none' ? 0 : 1, durationSeconds: 60 })),
      }),
      'POST /api/studio/books/b1/narration': (init?: RequestInit) => {
        starts.push(String(init?.body));
        done = starts.length === 2;
        return { started: true };
      },
    });
    await app();
    await screen.findByRole('button', { name: '2 outdated' });
    await waitFor(async () => expect(off(await primary('Narrate remaining'))).toBe(false));
    expect(screen.queryByRole('button', { name: 'Narrate outdated (2)' })).toBeNull();
    await choose('Book actions', 'Narrate outdated (2)');
    await waitFor(async () => expect(off(await primary('Narrate remaining'))).toBe(false));
    await userEvent.click(screen.getByRole('button', { name: '2 outdated' }));
    const button = screen.getByRole('button', { name: 'Narrate outdated (2)' });
    const search = screen.getByRole('searchbox', { name: 'Search chapters' });
    await userEvent.type(search, 'Chương 1');
    expect(screen.queryByRole('button', { name: 'Narrate outdated (2)' })).toBeNull(); // it would act on a hidden chapter
    await userEvent.clear(search);
    expect(button).toBeTruthy();
    screen.getByRole('button', { name: 'Narrate outdated (2)' }).focus();
    await userEvent.keyboard('{Enter}');
    await waitFor(() => expect(starts).toEqual(['{"chapters":["c1","c3"]}', '{"chapters":["c1","c3"]}']));
    await waitFor(() => expect(screen.queryByRole('button', { name: /^Narrate outdated/ })).toBeNull());
    expect(document.activeElement).toBe(screen.getByRole('searchbox', { name: 'Search chapters' }));
    expect((await openMenu('Book actions')).queryByRole('menuitem', { name: /^Narrate outdated/ })).toBeNull();
  });

  it('blocks chapter narration without a saved voice and says why', async () => {
    const f = routeFetch({ '/api/studio/books/b1': detail, [ttsRoute]: tts, '/api/studio/books/b1/narration': idle });
    await app();
    await waitFor(() => expect(document.getElementById('narrate-reason')?.textContent).toMatch(/narrator voice first/));
    const item = (await openMenu('Actions for Chương 1')).getByRole('menuitem', { name: /^Narrate/ });
    expect(off(item)).toBe(true);
    expect(item.textContent).toMatch(/narrator voice first/);
    await userEvent.click(item);
    expect(narrationStarted(f)).toBe(false);
  });

  it('reports a refused start of one chapter', async () => {
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
      'POST /api/studio/books/b1/narration': () => new Response(JSON.stringify({ error: 'a narration job is already running' }), { status: 409 }),
    });
    await app();
    await waitFor(async () => expect(off(await primary('Narrate remaining'))).toBe(false));
    await choose('Actions for Chương 1', 'Narrate');
    expect((await screen.findByRole('alert')).textContent).toContain('already running');
  });

  it('keeps the popover open with the reason when saving the voice is refused, and narrates nothing', async () => {
    const f = routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: { ...tts, voices: [voice, { ...voice, id: 'Mai Anh', name: 'Mai Anh' }] },
      '/api/studio/books/b1/narration': idle,
      'PUT /api/studio/books/b1/voice': () => new Response(JSON.stringify({ error: 'narration is running for this book' }), { status: 409 }),
    });
    await app();
    const popover = await openVoice();
    await userEvent.click(popover.getByRole('option', { name: /Mai Anh/ }));
    await userEvent.click(popover.getByRole('button', { name: 'Save' }));
    expect((await popover.findByRole('alert')).textContent).toContain('narration is running');
    expect(popover.getByRole('option', { name: /Mai Anh/ }).getAttribute('aria-selected')).toBe('true');
    expect(narrationStarted(f)).toBe(false);
  });

  it('offers Publish when every chapter is already narrated', async () => {
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': {
        job: null,
        chapters: [{ id: 'c1', state: 'ready', parts: 1, durationSeconds: 60 }, { id: 'c2', state: 'ready', parts: 1, durationSeconds: 30 }],
      },
      '/api/studio/publish': { configured: false, target: '' },
    });
    await app();
    await userEvent.click(await primary('Publish'));
    expect(await screen.findByRole('dialog', { name: 'Publish' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Narrate remaining' })).toBeNull();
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
    expect(screen.getByText('Failed').closest('[role="listitem"]')?.querySelector('a')?.title).toContain('Failed: engine exploded');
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
    const btn = await primary('Narrate remaining');
    await waitFor(() => expect(off(btn)).toBe(false));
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
    const btn = (await openVoice()).getByRole('button', { name: 'Preview voice' });
    await waitFor(() => expect(btn.getAttribute('aria-disabled')).toBe('false'));
    await userEvent.click(btn);
    expect((await screen.findByRole('alert')).textContent).toContain('blocked');
    expect(revoke).toHaveBeenCalledWith('blob:y');
  });
});

describe('chapter player', () => {
  const chapter = { id: 'c1', title: 'Chương 1', excluded: false, paragraphs: [{ kind: 'text', sentences: [{ id: 'a', text: 'Một.' }] }] };
  const parts = { state: 'stale', audioVersion: 'v1', durationSeconds: 600, sentences: [], parts: [{ index: 1, durationSeconds: 400 }, { index: 2, durationSeconds: 200 }] };
  const player = () => within(screen.getByRole('group', { name: 'Chapter audio' }));
  beforeEach(() => {
    FakeAudio.instances = [];
    vi.stubGlobal('Audio', FakeAudio);
  });

  it('plays every part as one, does not start by itself and marks outdated audio', async () => {
    routeFetch({
      '/api/studio/books/b1': detail,
      '/api/studio/books/b1/chapters/c1': chapter,
      '/api/studio/books/b1/chapters/c1/preview': parts,
      '/api/studio/books/b1/narration': { job: null, chapters: [{ id: 'c1', state: 'stale', parts: 2, durationSeconds: 600, audioVersion: 'v1' }] },
    });
    await app('/books/b1/chapters/c1');
    const play = await screen.findByRole('button', { name: 'Play audio' });
    expect(player().getByText('Outdated').getAttribute('title')).toMatch(/changed after this audio/);
    expect(player().getByText('10:00')).toBeTruthy();
    // The first Part is loaded by an effect; playback would have started in the same step.
    await waitFor(() => expect(FakeAudio.last.src).toBe('/api/studio/books/b1/chapters/c1/audio/1?v=v1'));
    expect(FakeAudio.last.paused).toBe(true);
    await waitFor(() => expect((play as HTMLButtonElement).disabled).toBe(false));
    await userEvent.click(play);
    expect(FakeAudio.last.paused).toBe(false);
    fireEvent.change(player().getByRole('slider', { name: 'Position' }), { target: { value: '450' } });
    await waitFor(() => expect(FakeAudio.last.src).toBe('/api/studio/books/b1/chapters/c1/audio/2?v=v1'));
    await userEvent.selectOptions(player().getByRole('combobox', { name: 'Playback speed' }), '1.5');
    expect(FakeAudio.last.playbackRate).toBe(1.5);
    await userEvent.click(player().getByRole('button', { name: 'Pause audio' }));
    expect(FakeAudio.last.paused).toBe(true);
  });

  it('plays from the first part again after the last one ended', async () => {
    routeFetch({
      '/api/studio/books/b1': detail,
      '/api/studio/books/b1/chapters/c1': chapter,
      '/api/studio/books/b1/chapters/c1/preview': { ...parts, state: 'ready' },
      '/api/studio/books/b1/narration': { job: null, chapters: [{ id: 'c1', state: 'ready', parts: 2, durationSeconds: 600, audioVersion: 'v1' }] },
    });
    await app('/books/b1/chapters/c1');
    const play = (await screen.findByRole('button', { name: 'Play audio' })) as HTMLButtonElement;
    await waitFor(() => expect(play.disabled).toBe(false));
    await userEvent.click(play);
    const audio = FakeAudio.last;
    const end = () =>
      act(() => {
        audio.ended = true;
        audio.dispatchEvent(new Event('ended'));
      });
    end();
    await waitFor(() => expect(audio.src).toBe('/api/studio/books/b1/chapters/c1/audio/2?v=v1'));
    end();
    await userEvent.click(await screen.findByRole('button', { name: 'Play audio' }));
    await waitFor(() => expect(audio.src).toBe('/api/studio/books/b1/chapters/c1/audio/1?v=v1'));
    expect(audio.currentTime).toBe(0);
    expect(audio.paused).toBe(false);
  });

  it.each(['failed', 'running'])('says that the audio is from an earlier narration while the chapter is %s', async (state) => {
    routeFetch({
      '/api/studio/books/b1': detail,
      '/api/studio/books/b1/chapters/c1': chapter,
      '/api/studio/books/b1/chapters/c1/preview': parts,
      '/api/studio/books/b1/narration': { job: null, chapters: [{ id: 'c1', state, parts: 2, durationSeconds: 600, audioVersion: 'v1' }] },
    });
    await app('/books/b1/chapters/c1');
    await screen.findByRole('button', { name: 'Play audio' });
    expect(player().getByText('Earlier audio').getAttribute('title')).toBe('This audio is from an earlier narration.');
    expect(player().queryByText('Outdated')).toBeNull();
  });

  it('stays silent when the position is moved back after the chapter ended', async () => {
    routeFetch({
      '/api/studio/books/b1': detail,
      '/api/studio/books/b1/chapters/c1': chapter,
      '/api/studio/books/b1/chapters/c1/preview': { ...parts, state: 'ready' },
      '/api/studio/books/b1/narration': { job: null, chapters: [{ id: 'c1', state: 'ready', parts: 2, durationSeconds: 600, audioVersion: 'v1' }] },
    });
    await app('/books/b1/chapters/c1');
    const button = (await screen.findByRole('button', { name: 'Play audio' })) as HTMLButtonElement;
    await waitFor(() => expect(button.disabled).toBe(false));
    await userEvent.click(button);
    const audio = FakeAudio.last;
    const end = () =>
      act(() => {
        audio.paused = true;
        audio.ended = true;
        audio.dispatchEvent(new Event('ended'));
      });
    end();
    await waitFor(() => expect(audio.src).toBe('/api/studio/books/b1/chapters/c1/audio/2?v=v1'));
    end();
    audio.ended = false;
    fireEvent.change(player().getByRole('slider', { name: 'Position' }), { target: { value: '100' } });
    await waitFor(() => expect(audio.src).toBe('/api/studio/books/b1/chapters/c1/audio/1?v=v1'));
    await waitFor(() => expect((player().getByRole('button', { name: 'Play audio' }) as HTMLButtonElement).disabled).toBe(false));
    expect(audio.paused).toBe(true);
    await userEvent.click(player().getByRole('button', { name: 'Play audio' }));
    expect(audio.paused).toBe(false);
    expect(audio.currentTime).toBe(100);
  });

  it('loads the new audio when the chapter was narrated again, without starting it', async () => {
    vi.stubGlobal('EventSource', FakeEventSource);
    let version = 'v1';
    routeFetch({
      '/api/studio/books/b1': detail,
      '/api/studio/books/b1/chapters/c1': chapter,
      '/api/studio/books/b1/chapters/c1/preview': () => ({ ...parts, state: 'ready', audioVersion: version }),
      '/api/studio/books/b1/narration': () => ({ job: null, chapters: [{ id: 'c1', state: 'ready', parts: 2, durationSeconds: 600, audioVersion: version }] }),
    });
    await app('/books/b1/chapters/c1');
    const play = (await screen.findByRole('button', { name: 'Play audio' })) as HTMLButtonElement;
    await waitFor(() => expect(play.disabled).toBe(false));
    await userEvent.click(play);
    const old = FakeAudio.last;
    expect(old.paused).toBe(false); // or "the old audio was stopped" below would prove nothing
    version = 'v2';
    act(() => FakeEventSource.last.emit({ seq: 1, kind: 'chapter-done', bookId: 'b1', chapterId: 'c1' }));
    await waitFor(() => expect(FakeAudio.last.src).toBe('/api/studio/books/b1/chapters/c1/audio/1?v=v2'));
    expect(old.paused).toBe(true);
    expect(FakeAudio.last.paused).toBe(true);
  });

  it('shows why the audio could not be loaded', async () => {
    routeFetch({
      '/api/studio/books/b1': detail,
      '/api/studio/books/b1/chapters/c1': chapter,
      '/api/studio/books/b1/narration': { job: null, chapters: [{ id: 'c1', state: 'ready', parts: 1, durationSeconds: 6, audioVersion: 'v1' }] },
    });
    await app('/books/b1/chapters/c1');
    expect(await screen.findByRole('group', { name: 'Chapter audio' })).toBeTruthy();
    expect((await player().findByRole('alert')).textContent).toBe('not found');
  });

  it('renders nothing for a chapter without audio', async () => {
    routeFetch({ '/api/studio/books/b1': detail, '/api/studio/books/b1/chapters/c1': chapter, '/api/studio/books/b1/narration': idle });
    await app('/books/b1/chapters/c1');
    await screen.findByText('Một.');
    expect(screen.queryByRole('group', { name: 'Chapter audio' })).toBeNull();
  });
});

describe('NarrationPanel review fixes', () => {
  it('offers Narrate remaining after the voice was changed even though every chapter was ready', async () => {
    let changed = false;
    routeFetch({
      '/api/studio/books/b1': () => ({ ...detail, voice: changed ? 'Mai Anh' : 'Hải Đăng' }),
      [ttsRoute]: { ...tts, voices: [voice, { ...voice, id: 'Mai Anh', name: 'Mai Anh' }] },
      '/api/studio/books/b1/narration': () => ({
        job: null,
        chapters: ['c1', 'c2'].map((id) => ({ id, state: changed ? 'stale' : 'ready', parts: 1, durationSeconds: 60 })),
      }),
      'PUT /api/studio/books/b1/voice': () => {
        changed = true;
        return detail;
      },
    });
    await app();
    await primary('Publish');
    const popover = await openVoice();
    await userEvent.click(popover.getByRole('option', { name: /Mai Anh/ }));
    await userEvent.click(popover.getByRole('button', { name: 'Save' }));
    expect(off(await primary('Narrate remaining'))).toBe(false);
    expect(screen.getByRole('button', { name: '2 outdated' })).toBeTruthy();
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
    expect(await primary('Publish')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
  });

  it('keeps the selection when the server refuses to start', async () => {
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
      'POST /api/studio/books/b1/narration': () => new Response(JSON.stringify({ error: 'a narration job is already running' }), { status: 409 }),
    });
    await app();
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select Chương 1' }));
    await waitFor(async () => expect(off(await primary('Narrate remaining'))).toBe(false));
    await userEvent.click(within(screen.getByRole('group', { name: 'Selected chapters' })).getByRole('button', { name: 'Narrate' }));
    expect((await screen.findByRole('alert')).textContent).toContain('already running');
    expect((screen.getByRole('checkbox', { name: 'Select Chương 1' }) as HTMLInputElement).checked).toBe(true);
  });

  it('points the narrate button of a chapter to the reason it is blocked', async () => {
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
      '/api/studio/books/b1/chapters/c1': { id: 'c1', title: 'Chương 1', excluded: false, paragraphs: [] },
    });
    await app('/books/b1/chapters/c1');
    const button = within(await screen.findByRole('toolbar', { name: 'Chapter' })).getByRole('button', { name: 'Narrate' });
    await waitFor(() => expect(why(button)).toBe('Choose and save a narrator voice first'));
    expect(off(button)).toBe(true);
  });
});

describe('Console over the event stream', () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    localStorage.clear();
    vi.stubGlobal('EventSource', FakeEventSource);
  });

  const running = { job: { id: 'j1', bookId: 'b1', state: 'running', chunksDone: 0, chunksTotal: 3, chapterId: 'c1' }, chapters: [] };
  const rows = () => screen.queryAllByRole('listitem').filter((li) => li.closest('[aria-label="Console entries"]'));

  it('shows the Book’s entries and those without a Book, reloads on narration events only and clears', async () => {
    let narrationCalls = 0;
    const f = routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': () => {
        narrationCalls++;
        return running;
      },
      'DELETE /api/studio/console': 204,
    });
    await app();
    expect(screen.getByText('No entries to show.')).toBeTruthy();
    const before = narrationCalls;
    act(() => {
      FakeEventSource.last.open();
      FakeEventSource.last.snapshot([]);
      FakeEventSource.last.emit({ seq: 1, kind: 'chunk-started', bookId: 'b1', chapterTitle: 'Chương 1', chunk: 1, chunks: 3, text: 'Tôi đi học.', job: running.job as never });
      FakeEventSource.last.emit({ seq: 2, kind: 'chunk-started', bookId: 'other', text: 'Other book.' });
      FakeEventSource.last.emit({ seq: 3, kind: 'tts-unreachable', source: 'tts', level: 'error', error: 'no route' });
    });
    expect(await screen.findByText('Tôi đi học.')).toBeTruthy();
    expect(rows().map((r) => r.textContent)).toEqual([expect.stringContaining('Narrating passage 1 of 3: Tôi đi học.'), expect.stringContaining('The TTS service is not reachable: no route')]);
    expect(screen.queryByText(/Other book/)).toBeNull();
    // Chunk events move progress without a fetch; a job event fetches the full state.
    expect(narrationCalls).toBe(before);
    act(() => FakeEventSource.last.emit({ seq: 4, kind: 'publish-done', source: 'publish', bookId: 'b1' }));
    expect(narrationCalls).toBe(before);
    act(() => FakeEventSource.last.emit({ seq: 5, kind: 'chapter-done', bookId: 'b1', job: running.job as never }));
    await waitFor(() => expect(narrationCalls).toBeGreaterThan(before));
    await userEvent.click(screen.getByRole('button', { name: 'All Books' }));
    expect(screen.getByText(/Other book/)).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Clear' }));
    expect(f.mock.calls.some(([u, i]) => String(u) === '/api/studio/console' && i?.method === 'DELETE')).toBe(true);
    act(() => FakeEventSource.last.emit({ seq: 6, kind: 'cleared' }));
    expect(await screen.findByText('No entries to show.')).toBeTruthy();
    // The button that emptied the list keeps the focus, and does nothing more.
    const clear = screen.getByRole('button', { name: 'Clear' });
    expect(document.activeElement).toBe(clear);
    expect(clear.getAttribute('aria-disabled')).toBe('true');
    const calls = f.mock.calls.length;
    await userEvent.click(clear);
    await userEvent.click(screen.getByRole('button', { name: 'Copy' }));
    expect(f.mock.calls.length).toBe(calls);
  });

  it('takes the progress of the running job only, and reloads after a restart of Studio', async () => {
    let narrationCalls = 0;
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': () => {
        narrationCalls++;
        return running;
      },
    });
    await app();
    await screen.findByText(/0 of 3 passages/);
    const older = { ...running.job, id: 'j0', chunksDone: 3 };
    act(() => FakeEventSource.last.snapshot([{ seq: 1, kind: 'job-ended', bookId: 'b1', job: older as never }]));
    expect(screen.getByText(/0 of 3 passages/)).toBeTruthy();
    act(() => FakeEventSource.last.emit({ seq: 2, kind: 'chunk-done', bookId: 'b1', job: { ...running.job, chunksDone: 2 } as never }));
    expect(screen.getByText(/2 of 3 passages/)).toBeTruthy();
    const before = narrationCalls;
    act(() => FakeEventSource.last.snapshot([{ seq: 1, kind: 'studio-started', source: 'studio' }], 'run-2'));
    await waitFor(() => expect(narrationCalls).toBeGreaterThan(before));
  });

  it('keeps and remembers the filters', async () => {
    routeFetch({ '/api/studio/books/b1': detail, [ttsRoute]: tts, '/api/studio/books/b1/narration': idle });
    const view = await app();
    act(() =>
      FakeEventSource.last.snapshot([
        { seq: 1, kind: 'export-done', source: 'export', bookId: 'b1' },
        { seq: 2, kind: 'publish-failed', source: 'publish', level: 'error', bookId: 'b1', error: 'refused' },
        { seq: 3, kind: 'tts-retry', source: 'tts', level: 'warning', bookId: 'b1', chunk: 2, attempt: 2 },
      ])
    );
    expect(rows()).toHaveLength(3);
    await userEvent.click(screen.getByRole('checkbox', { name: 'Warnings and errors only' }));
    expect(rows()).toHaveLength(2);
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Source' }), 'publish');
    expect(rows()).toHaveLength(1);
    expect(JSON.parse(localStorage.getItem('audiobook.studio.console') ?? '')).toEqual({ source: 'publish', problemsOnly: true, allBooks: false });
    view.unmount();
    await app();
    expect((screen.getByRole('checkbox', { name: 'Warnings and errors only' }) as HTMLInputElement).checked).toBe(true);
    expect((screen.getByRole('combobox', { name: 'Source' }) as HTMLSelectElement).value).toBe('publish');
  });

  it('copies the shown rows as plain text', async () => {
    routeFetch({ '/api/studio/books/b1': detail, [ttsRoute]: tts, '/api/studio/books/b1/narration': idle });
    const user = userEvent.setup(); // its clipboard stands in for the browser's
    await app();
    act(() =>
      FakeEventSource.last.snapshot([
        { seq: 1, kind: 'publish-failed', source: 'publish', level: 'error', bookId: 'b1', chapterTitle: 'Chương 1', error: 'refused', details: 'line one\nline two' },
        { seq: 2, kind: 'export-done', source: 'export', bookId: 'other' },
      ])
    );
    await user.click(screen.getByRole('button', { name: 'Copy' }));
    expect(await screen.findByText('Copied.')).toBeTruthy();
    const text = await navigator.clipboard.readText();
    expect(text).toContain('| Error | Publish | Publish failed: refused | Chương 1');
    expect(text).toContain('\n    line one\n    line two');
    expect(text).not.toContain('EPUB');
    vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValueOnce(new Error('denied'));
    await user.click(screen.getByRole('button', { name: 'Copy' }));
    expect(await screen.findByText('Could not copy.')).toBeTruthy();
  });

  it('counts new errors on the closed panel until the Console is opened, and announces only errors', async () => {
    routeFetch({ '/api/studio/books/b1': detail, [ttsRoute]: tts, '/api/studio/books/b1/narration': idle });
    renderStudio('/books/b1');
    await screen.findByRole('button', { name: 'Book actions' });
    const said = () => screen.getByTestId('console-announcer').textContent;
    act(() => FakeEventSource.last.snapshot([{ seq: 1, kind: 'export-failed', source: 'export', level: 'error', bookId: 'b1', error: 'old' }]));
    expect(screen.getByRole('button', { name: '1 new error' })).toBeTruthy();
    expect(said()).toBe(''); // what was there before is not news
    act(() => FakeEventSource.last.emit({ seq: 2, kind: 'export-done', source: 'export', bookId: 'b1' }));
    act(() => FakeEventSource.last.emit({ seq: 3, kind: 'publish-failed', source: 'publish', level: 'warning', bookId: 'b1' }));
    expect(said()).toBe('');
    act(() => FakeEventSource.last.emit({ seq: 4, kind: 'publish-failed', source: 'publish', level: 'error', bookId: 'b1', error: 'refused' }));
    act(() => FakeEventSource.last.emit({ seq: 5, kind: 'publish-failed', source: 'publish', level: 'error', bookId: 'other', error: 'elsewhere' }));
    expect(said()).toBe('Publish failed: refused');
    expect(screen.getByRole('contentinfo')).toBeTruthy(); // it never opens by itself
    await userEvent.click(screen.getByRole('button', { name: '2 new errors' }));
    await userEvent.click(screen.getByRole('button', { name: 'Close panel' }));
    expect(screen.queryByRole('button', { name: /new error/ })).toBeNull();
  });

  it('links a Chapter, and leaves a deleted one as text', async () => {
    routeFetch({
      '/api/studio/books/b1': detail,
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': idle,
      '/api/studio/books/b1/chapters/c2': { id: 'c2', title: 'Chương 2', excluded: false, paragraphs: [] },
    });
    await app();
    act(() =>
      FakeEventSource.last.snapshot([
        { seq: 1, kind: 'split', source: 'text', bookId: 'b1', chapterId: 'gone', chapterTitle: 'Deleted one' },
        { seq: 2, kind: 'split', source: 'text', bookId: 'b1', chapterId: 'c2', chapterTitle: 'Chương 2' },
      ])
    );
    const list = within(screen.getByRole('list', { name: 'Console entries' }));
    expect(list.getByText('Deleted one').tagName).toBe('SPAN');
    await userEvent.click(list.getByRole('button', { name: 'Chương 2' }));
    expect(await screen.findByRole('tab', { name: /Chương 2/, selected: true })).toBeTruthy();
  });

  it('offers a way back when the Book a link leads to is gone', async () => {
    routeFetch({ '/api/studio/books/b1': () => new Response('{"error":"not found"}', { status: 404 }) });
    renderStudio('/books/b1');
    expect((await screen.findByRole('alert')).textContent).toBe('not found');
    expect(screen.getByRole('link', { name: 'All books' }).getAttribute('href')).toBe('/');
  });

  it('works by keyboard: one row in the tab order, arrows move, Enter opens the details', async () => {
    routeFetch({ '/api/studio/books/b1': detail, [ttsRoute]: tts, '/api/studio/books/b1/narration': idle });
    const user = userEvent.setup();
    await app();
    act(() =>
      FakeEventSource.last.snapshot(
        [1, 2, 3].map((seq) => ({ seq, kind: 'publish-failed', source: 'publish' as const, level: 'error' as const, bookId: 'b1', error: `e${seq}`, details: seq === 2 ? 'the whole reason' : undefined }))
      )
    );
    const row = (seq: number) => document.querySelector<HTMLElement>(`[data-row="${seq}"]`)!;
    expect([1, 2, 3].map((n) => row(n).tabIndex)).toEqual([-1, -1, 0]);
    act(() => row(3).focus());
    await user.keyboard('{ArrowUp}');
    expect(document.activeElement).toBe(row(2));
    await user.keyboard('{Enter}');
    expect(screen.getByText('the whole reason')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Hide details' })).toBeTruthy();
    await user.keyboard(' ');
    expect(screen.queryByText('the whole reason')).toBeNull();
    await user.keyboard('{Home}');
    expect(document.activeElement).toBe(row(1));
    await user.keyboard('{ArrowUp}{PageDown}');
    expect(document.activeElement).toBe(row(3));
    await user.keyboard('{PageUp}{End}{ArrowDown}');
    expect(document.activeElement).toBe(row(3));
    await user.tab();
    expect(document.activeElement?.closest('[aria-label="Console entries"]')).toBeNull();
    // The focused row is dropped: the focus stays in the list.
    act(() => row(3).focus());
    act(() => FakeEventSource.last.snapshot([{ seq: 9, kind: 'export-done', source: 'export', bookId: 'b1' }]));
    expect(document.activeElement).toBe(row(9));
    act(() => FakeEventSource.last.emit({ seq: 10, kind: 'cleared' }));
    expect(document.activeElement).toBe(screen.getByTestId('console-scroller'));
  });

  it('keeps showing the running job after Clear', async () => {
    routeFetch({ '/api/studio/books/b1': detail, [ttsRoute]: tts, '/api/studio/books/b1/narration': running });
    await app();
    await screen.findByText(/0 of 3 passages/);
    const job = { ...running.job, chunksDone: 2 } as never;
    act(() => FakeEventSource.last.snapshot([{ seq: 1, kind: 'chunk-started', bookId: 'b1', chapterTitle: 'Chương 1', chunk: 3, chunks: 3, text: 'Trời mưa.', job }]));
    for (const seq of [2, 3]) act(() => FakeEventSource.last.emit({ seq, kind: 'cleared' }));
    expect(screen.getByText('No entries to show.')).toBeTruthy();
    expect(screen.getByText(/2 of 3 passages/)).toBeTruthy();
    expect(screen.getByText('Trời mưa.')).toBeTruthy();
    // A new run of Studio has nothing of it.
    act(() => FakeEventSource.last.snapshot([], 'run-2'));
    expect(screen.queryByText('Trời mưa.')).toBeNull();
  });

  it('starts the list over after a restart of Studio, where the numbers start over too', async () => {
    routeFetch({ '/api/studio/books/b1': detail, [ttsRoute]: tts, '/api/studio/books/b1/narration': idle });
    await app();
    const failed = { seq: 1, kind: 'export-failed', source: 'export' as const, bookId: 'b1', error: 'no', details: 'why it failed' };
    act(() => FakeEventSource.last.snapshot([failed]));
    await userEvent.click(screen.getByRole('button', { name: 'Show details' }));
    expect(screen.getByText('why it failed')).toBeTruthy();
    act(() => FakeEventSource.last.snapshot([failed], 'run-2'));
    expect(screen.queryByText('why it failed')).toBeNull();
  });

  it('does not offer to resume while narration cannot start', async () => {
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: { ...tts, ffmpeg: false },
      '/api/studio/books/b1/narration': { job: { ...running.job, state: 'cancelled', plan: ['c1'], finished: [] }, chapters: [] },
    });
    await app();
    const resume = await screen.findByRole('button', { name: 'Resume narration' });
    await waitFor(() => expect(why(resume)).toBe('ffmpeg was not found. Install it to create audio.'));
    expect((resume as HTMLButtonElement).disabled).toBe(true);
  });

  it('announces an error again when it happens again, with its Chapter', async () => {
    routeFetch({ '/api/studio/books/b1': detail, [ttsRoute]: tts, '/api/studio/books/b1/narration': idle });
    renderStudio('/books/b1');
    await screen.findByRole('button', { name: 'Book actions' });
    const said = () => screen.getByTestId('console-announcer').firstElementChild;
    act(() => FakeEventSource.last.snapshot([]));
    const failed = { kind: 'chapter-failed', level: 'error' as const, bookId: 'b1', chapterTitle: 'Chương 1', error: 'no route' };
    act(() => FakeEventSource.last.emit({ seq: 1, ...failed }));
    const first = said();
    expect(first?.textContent).toBe('Chapter failed: no route · Chương 1');
    act(() => FakeEventSource.last.emit({ seq: 2, ...failed }));
    expect(said()?.textContent).toBe(first?.textContent);
    expect(said()).not.toBe(first); // a new node is read out again
  });

  it('pauses and resumes from the job line', async () => {
    const calls: string[] = [];
    let state = 'running';
    routeFetch({
      '/api/studio/books/b1': { ...detail, voice: 'Hải Đăng' },
      [ttsRoute]: tts,
      '/api/studio/books/b1/narration': () => ({ job: { ...running.job, state, plan: ['c1', 'c2'], finished: [] }, chapters: [] }),
      'DELETE /api/studio/books/b1/narration': () => {
        state = 'cancelled';
        calls.push('pause');
        return {};
      },
      'POST /api/studio/books/b1/narration': (init?: RequestInit) => {
        calls.push(`resume ${init?.body}`);
        return { started: true };
      },
    });
    await app();
    await userEvent.click(await screen.findByRole('button', { name: 'Pause narration' }));
    await userEvent.click(await screen.findByRole('button', { name: 'Resume narration' }));
    await waitFor(() => expect(calls).toEqual(['pause', expect.stringContaining('resume')]));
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
