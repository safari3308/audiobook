import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Route, Routes, useLocation } from 'react-router-dom';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { FakeEventSource } from '../test/fakeEventSource';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { openVoice } from '../test/studio';
import { BookPage } from './BookPage';
import { ChapterPage } from './ChapterPage';

const book = {
  id: 'b1', title: 'Dế Mèn', author: 'Tô Hoài', language: 'vi', voice: 'Hải Đăng', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: 5, createdAt: '', updatedAt: '1',
  chapters: [
    { id: 'c1', title: 'Chương 1', excluded: false, paragraphCount: 1, characterCount: 10 },
    { id: 'c2', title: 'Chương 2', excluded: false, paragraphCount: 1, characterCount: 10 },
    { id: 'c3', title: 'Chương 3', excluded: false, paragraphCount: 1, characterCount: 10 },
    { id: 'c4', title: 'Chương 6', excluded: false, paragraphCount: 1, characterCount: 10 }, // 4 and 5 are missing
    { id: 'c5', title: 'Chương 7', excluded: true, paragraphCount: 1, characterCount: 10 },
  ],
};
const voice = { id: 'Hải Đăng', name: 'Hải Đăng', gender: 'male', description: '', languages: ['vi'] };
const ttsOk = { reachable: true, ffmpeg: true, voices: [voice] };
const idle = { job: null, chapters: [] };
const withProblems = {
  job: null,
  chapters: [
    { id: 'c1', state: 'failed', parts: 0, durationSeconds: 0, error: 'engine exploded' },
    { id: 'c2', state: 'stale', parts: 1, durationSeconds: 5 },
    { id: 'c3', state: 'ready', parts: 1, durationSeconds: 5 },
    { id: 'c5', state: 'failed', parts: 0, durationSeconds: 0, error: 'excluded, ignored' },
  ],
};
const running = {
  job: { bookId: 'b1', state: 'running', chapterId: 'c2', chunksDone: 1, chunksTotal: 4, plan: ['c1', 'c2', 'c3'], finished: ['c1'], chapterNumber: 2, chapterChunksDone: 1, chapterChunksTotal: 2 },
  chapters: [{ id: 'c1', state: 'ready', parts: 1, durationSeconds: 5 }, { id: 'c2', state: 'running', parts: 0, durationSeconds: 0 }],
};

let here = '';
function Where() {
  here = useLocation().pathname;
  return null;
}
function app(routes: Record<string, unknown> = {}, route = '/books/b1') {
  routeFetch({
    '/api/info': { name: 'audiobook', version: 't', mode: 'studio' },
    '/api/studio/books/b1': book,
    '/api/studio/books/b1/narration': idle,
    '/api/studio/tts?lang=vi': ttsOk,
    '/api/studio/books/b1/chapters/c1': { id: 'c1', title: 'Chương 1', excluded: false, paragraphs: [] },
    '/api/studio/books/b1/chapters/c2': { id: 'c2', title: 'Chương 2', excluded: false, paragraphs: [] },
    '/api/studio/books/b1/chapters/c4': { id: 'c4', title: 'Chương 6', excluded: false, paragraphs: [] },
    ...routes,
  });
  return renderWithProviders(
    <>
      <Where />
      <Routes>
        <Route path="books/:id" element={<BookPage />}>
          <Route path="chapters/:cid" element={<ChapterPage />} />
        </Route>
      </Routes>
    </>,
    route
  );
}
const panel = () => screen.getByLabelText('Panel');
const line = () => within(screen.getByRole('contentinfo')); // the closed panel
const remember = (over: object) => localStorage.setItem('audiobook.studio.layout.b1', JSON.stringify({ panel: { height: 300, open: true, tab: 'narration', ...over } }));
const loaded = () => screen.findByRole('button', { name: 'Book actions' });
const stored = () => JSON.parse(localStorage.getItem('audiobook.studio.layout.b1') ?? 'null');

beforeEach(() => {
  activateLocale('en');
  vi.stubGlobal('caches', undefined);
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => vi.unstubAllGlobals());

describe('bottom panel in the Book workspace', () => {
  it('holds only the job line, the feed and Problems: the narration controls are in the action bar', async () => {
    remember({});
    app();
    const narration = await screen.findByRole('tab', { name: 'Narration' });
    expect(narration.getAttribute('aria-selected')).toBe('true');
    expect(within(panel()).getByRole('region', { name: 'Narration feed' })).toBeTruthy();
    expect(within(panel()).queryByRole('button', { name: /^Narrate/ })).toBeNull();
    const bar = within(screen.getByRole('banner'));
    expect(bar.getByRole('button', { name: /^Narrator voice/ })).toBeTruthy();
    expect(bar.getByRole('button', { name: 'Narrate remaining' })).toBeTruthy();
  });

  it('shows the job line with chapters, percentage and a progress bar, and a dot, while running', async () => {
    remember({});
    app({ '/api/studio/books/b1/narration': running });
    await loaded();
    expect(await within(panel()).findByText('Narrating 1 of 3 chapters')).toBeTruthy();
    expect(within(panel()).getByText('33%')).toBeTruthy();
    expect(within(panel()).getByRole('progressbar', { name: 'Narration progress' })).toBeTruthy();
    expect(screen.getByRole('tab', { name: 'Narration, running' })).toBeTruthy();
    expect(within(screen.getByRole('banner')).getByRole('button', { name: 'Pause' })).toBeTruthy();
  });

  it('starts closed, as one line with the latest news, the problems and the TTS state', async () => {
    vi.stubGlobal('EventSource', FakeEventSource);
    app({ '/api/studio/books/b1/narration': withProblems });
    await loaded();
    expect(panel().hidden).toBe(true);
    expect(line().getByText('Nothing narrated yet.')).toBeTruthy();
    expect(await line().findByText('TTS reachable')).toBeTruthy();
    expect(await line().findByRole('button', { name: 'Problems 3' })).toBeTruthy();
    expect(line().getByRole('button', { name: 'Open panel' }).title).toMatch(/^Open panel \((Ctrl|Cmd)\+J\)$/);
    act(() => FakeEventSource.last.emit({ seq: 1, kind: 'chunk-started', bookId: 'b1', chapterTitle: 'Chương 2', chunk: 3, chunks: 9 }));
    expect(line().getByText('Narrating Chương 2: passage 3 of 9')).toBeTruthy();
    act(() => FakeEventSource.last.emit({ seq: 2, kind: 'chapter-failed', bookId: 'b1', chapterTitle: 'Chương 2', error: 'engine exploded' }));
    expect(line().getByText('Failed: Chương 2. engine exploded')).toBeTruthy();
    act(() => FakeEventSource.last.emit({ seq: 3, kind: 'chapter-done', bookId: 'b1', chapterTitle: 'Chương 3' }));
    expect(line().getByText('Narrated Chương 3')).toBeTruthy();
  });

  it.each([
    ['running', 'Narration is running'],
    ['done', 'Narration finished.'],
    ['cancelled', 'Narration paused.'],
    ['failed', 'Some chapters failed.'],
  ])('tells from the job alone after a reload: %s', async (state, text) => {
    app({ '/api/studio/books/b1/narration': { ...running, job: { ...running.job, state } } });
    await loaded();
    expect(await line().findByText(text)).toBeTruthy();
  });

  it('announces the running job once: only the panel is a live region', async () => {
    remember({});
    app({ '/api/studio/books/b1/narration': running });
    await loaded();
    await within(panel()).findByText('Narrating 1 of 3 chapters');
    const live = screen.getAllByRole('status').filter((n) => n.textContent?.includes('Narrating'));
    expect(live).toHaveLength(1);
    expect(panel().contains(live[0])).toBe(true);
  });

  it('asks about the TTS service again when the window regains focus', async () => {
    app({ '/api/studio/tts?lang=vi': { reachable: false, ffmpeg: true, voices: [] } });
    await loaded();
    expect(await line().findByText('TTS not reachable')).toBeTruthy();
    routeFetch({
      '/api/info': { name: 'audiobook', version: 't', mode: 'studio' },
      '/api/studio/books/b1': book,
      '/api/studio/books/b1/narration': idle,
      '/api/studio/tts?lang=vi': ttsOk,
    });
    window.dispatchEvent(new Event('focus'));
    expect(await line().findByText('TTS reachable')).toBeTruthy();
  });

  it('shows an unreachable TTS service on the action bar and in the panel, and the voice can still be opened', async () => {
    remember({});
    app({ '/api/studio/tts?lang=vi': { reachable: false, ffmpeg: true, voices: [] } });
    await loaded();
    expect(await within(screen.getByRole('banner')).findByText(/TTS service is not reachable/)).toBeTruthy();
    expect(within(panel()).getByText('TTS not reachable')).toBeTruthy();
    const popover = await openVoice(); // the saved voice is listed even though the service sent none
    expect(popover.getByRole('option', { name: /Hải Đăng/ }).textContent).toContain('Not available now');
    expect((popover.getByRole('button', { name: 'Preview voice' }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('counts Problems (not excluded Chapters) and opens a Chapter from the list in one click', async () => {
    remember({});
    app({ '/api/studio/books/b1/narration': withProblems });
    const tab = await screen.findByRole('tab', { name: 'Problems 3' }); // failed c1, stale c2, gap before c4
    await userEvent.click(tab);
    const list = within(await screen.findByRole('list', { name: 'Problems' }));
    expect(list.getAllByRole('button')).toHaveLength(3);
    expect(list.getByText('Narration failed: engine exploded')).toBeTruthy();
    expect(list.getByText('Audio is outdated, narrate again')).toBeTruthy();
    expect(list.getByText('Chapters 4 to 5 are missing before this one')).toBeTruthy();
    expect(list.queryByText(/excluded, ignored/)).toBeNull();
    await userEvent.click(list.getByRole('button', { name: /Chương 6/ }));
    await waitFor(() => expect(here).toBe('/books/b1/chapters/c4'));
    const editorTab = screen.getAllByRole('tab').find((t) => t.id === 'editor-tab-chapter:c4')!;
    expect(editorTab.className).toContain('italic'); // opened as a preview tab
    expect(stored().panel.tab).toBe('problems');
  });

  it('shows no badge and says so when there are no problems', async () => {
    remember({});
    app({ '/api/studio/books/b1': { ...book, chapters: book.chapters.slice(0, 3) } });
    const tab = await screen.findByRole('tab', { name: 'Problems' });
    await userEvent.click(tab);
    expect(await screen.findByText('No problems found.')).toBeTruthy();
  });

  it('opens Problems from the closed panel', async () => {
    app({ '/api/studio/books/b1/narration': withProblems });
    await loaded();
    await userEvent.click(await line().findByRole('button', { name: 'Problems 3' }));
    expect(panel().hidden).toBe(false);
    expect(screen.getByRole('tab', { name: 'Problems 3' }).getAttribute('aria-selected')).toBe('true');
    expect(screen.queryByRole('contentinfo')).toBeNull(); // the panel replaces its line
  });

  it('Ctrl+J toggles the panel, and stays quiet while a modal dialog is open', async () => {
    app();
    await loaded();
    expect(panel().hidden).toBe(true); // closed until the author opens it
    await userEvent.keyboard('{Control>}j{/Control}');
    expect(panel().hidden).toBe(false);
    const dialog = document.createElement('div');
    dialog.setAttribute('aria-modal', 'true');
    document.body.append(dialog);
    await userEvent.keyboard('{Control>}j{/Control}');
    expect(panel().hidden).toBe(false);
    dialog.remove();
    await userEvent.keyboard('{Control>}j{/Control}');
    expect(panel().hidden).toBe(true);
  });

  it('remembers height, tab and open state per Book across a reload', async () => {
    const first = app();
    await loaded();
    await userEvent.click(line().getByRole('button', { name: 'Open panel' }));
    const handle = await screen.findByRole('separator', { name: 'Resize panel' });
    handle.focus();
    await userEvent.keyboard('{ArrowUp}{ArrowUp}{ArrowUp}');
    await userEvent.click(screen.getByRole('tab', { name: /^Problems/ }));
    await waitFor(() => expect(stored().panel).toEqual({ height: 368, open: true, tab: 'problems' }));
    expect(stored().tabs).toEqual([]); // the other parts are intact
    first.unmount();
    app();
    expect(await screen.findByRole('tab', { name: /^Problems/ })).toBeTruthy();
    expect(screen.getByRole('tab', { name: /^Problems/ }).getAttribute('aria-selected')).toBe('true');
    expect(panel().style.height).toBe('368px');
  });

  it('gives the editor the whole column back when the panel is maximized and restored', async () => {
    remember({});
    app();
    await screen.findByRole('tab', { name: 'Narration' });
    await userEvent.click(screen.getByRole('button', { name: 'Maximize panel' }));
    expect(screen.getByRole('region', { name: 'Chapters', hidden: true })).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Restore panel size' }));
    expect(screen.getByRole('separator', { name: 'Resize panel' })).toBeTruthy();
  });

  describe('a running job with the panel closed', () => {
    it('opens the panel on Narration, moves focus to its tab and keeps the stored height', async () => {
      remember({ open: false, tab: 'problems' });
      app({ '/api/studio/books/b1/narration': running });
      await loaded();
      await userEvent.click(line().getByRole('button', { name: /^Show narration:/ }));
      expect(panel().hidden).toBe(false);
      const tab = screen.getByRole('tab', { name: /^Narration/ });
      expect(tab.getAttribute('aria-selected')).toBe('true');
      expect(document.activeElement).toBe(tab);
      expect(stored().panel).toMatchObject({ height: 300, open: true, tab: 'narration' });
    });

    it('never rewrites the saved layout on load', async () => {
      remember({ open: false, tab: 'problems' });
      app({ '/api/studio/books/b1/narration': running });
      await screen.findByRole('button', { name: 'Pause' });
      expect(panel().hidden).toBe(true);
      expect(stored().panel).toEqual({ height: 300, open: false, tab: 'problems' });
    });

    it('pauses from the action bar; the button keeps focus and becomes Resume', async () => {
      let cancelled = false;
      app({
        '/api/studio/books/b1/narration': () => (cancelled ? { job: { ...running.job, state: 'cancelled' }, chapters: running.chapters } : running),
        'DELETE /api/studio/books/b1/narration': () => {
          cancelled = true;
          return 204;
        },
      });
      await userEvent.click(await screen.findByRole('button', { name: 'Pause' }));
      const resume = await screen.findByRole('button', { name: 'Resume' });
      expect(document.activeElement).toBe(resume);
      expect(screen.queryByRole('button', { name: 'Pause' })).toBeNull();
    });

    it('shows a failed pause as an alert and keeps the Pause button', async () => {
      app({
        '/api/studio/books/b1/narration': running,
        'DELETE /api/studio/books/b1/narration': () => new Response(JSON.stringify({ error: 'engine busy' }), { status: 500 }),
      });
      await userEvent.click(await screen.findByRole('button', { name: 'Pause' }));
      expect((await screen.findByRole('alert')).textContent).toContain('engine busy');
      expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Pause' }));
    });

    it('ignores the second half of a double click, which would pause what the first half started', async () => {
      const calls: string[] = [];
      let started = false;
      app({
        '/api/studio/books/b1/narration': () => (started ? running : idle),
        'POST /api/studio/books/b1/narration': () => {
          calls.push('start');
          started = true;
          return { started: true };
        },
        'DELETE /api/studio/books/b1/narration': () => {
          calls.push('pause');
          return 204;
        },
      });
      const narrate = await screen.findByRole('button', { name: 'Narrate remaining' });
      await waitFor(() => expect(narrate.getAttribute('aria-disabled')).toBe('false'));
      await userEvent.dblClick(narrate);
      await screen.findByRole('button', { name: 'Pause' });
      expect(calls).toEqual(['start']);
    });
  });

  it('says why the voice cannot change while a job runs, and links it to the controls', async () => {
    app({ '/api/studio/books/b1/narration': running });
    await screen.findByRole('button', { name: 'Pause' });
    const popover = await openVoice();
    const reason = popover.getByText('Pause narration to change the voice.');
    for (const control of [popover.getByRole('listbox', { name: 'Narrator voice' }), popover.getByRole('slider', { name: 'Speed' }), popover.getByRole('button', { name: 'Save' })]) {
      expect(control.getAttribute('aria-describedby')).toBe(reason.id);
    }
    expect((popover.getByRole('button', { name: 'Preview voice' }) as HTMLButtonElement).disabled).toBe(false); // it can still be heard
  });
});
