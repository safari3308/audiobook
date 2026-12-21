import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Route, Routes, useLocation } from 'react-router-dom';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders, routeFetch } from '../test/helpers';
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
const loaded = () => screen.findByLabelText('Panel');
const stored = () => JSON.parse(localStorage.getItem('audiobook.studio.layout.b1') ?? 'null');

beforeEach(() => {
  activateLocale('en');
  vi.stubGlobal('caches', undefined);
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => vi.unstubAllGlobals());

describe('bottom panel in the Book workspace', () => {
  it('holds the narration controls and the feed, and the Inspector has no Narration tab', async () => {
    app();
    const narration = await screen.findByRole('tab', { name: 'Narration' });
    expect(narration.getAttribute('aria-selected')).toBe('true');
    expect(within(panel()).getByRole('combobox', { name: 'Narrator voice' })).toBeTruthy();
    expect(within(panel()).getByRole('slider', { name: 'Speed' })).toBeTruthy();
    expect(within(panel()).getByRole('button', { name: 'Preview voice' })).toBeTruthy();
    expect(within(panel()).getByRole('button', { name: 'Save voice' })).toBeTruthy();
    expect(within(panel()).getByRole('button', { name: 'Narrate all chapters' })).toBeTruthy();
    expect(within(panel()).getByRole('region', { name: 'Narration feed' })).toBeTruthy();
    const inspector = within(screen.getByRole('complementary', { name: 'Book settings' }));
    expect(inspector.getAllByRole('tab').map((t) => t.textContent)).toEqual(['Metadata', 'Publish', 'Export']);
    expect(inspector.queryByRole('combobox', { name: 'Narrator voice' })).toBeNull();
  });

  it('shows the job line with chapters, percentage and a progress bar, a dot and the status bar while running', async () => {
    app({ '/api/studio/books/b1/narration': running });
    await loaded();
    expect(await within(panel()).findByText('Narrating 1 of 3 chapters')).toBeTruthy();
    expect(within(panel()).getByText('33%')).toBeTruthy();
    expect(within(panel()).getByRole('progressbar', { name: 'Narration progress' })).toBeTruthy();
    expect(within(panel()).getByRole('button', { name: 'Pause' })).toBeTruthy();
    expect(screen.getByRole('tab', { name: 'Narration, running' })).toBeTruthy();
    expect(within(screen.getByRole('contentinfo')).getByText('Narrating 1 of 3 chapters')).toBeTruthy();
  });

  it('keeps showing a running job in the status bar with the panel closed', async () => {
    app({ '/api/studio/books/b1/narration': running });
    await screen.findByRole('tab', { name: /^Narration/ });
    await userEvent.click(screen.getByRole('button', { name: 'Close panel' }));
    expect(panel().hidden).toBe(true);
    expect(await within(screen.getByRole('contentinfo')).findByText('Narrating 1 of 3 chapters')).toBeTruthy();
  });

  it('announces the running job once: only the panel is a live region', async () => {
    app({ '/api/studio/books/b1/narration': running });
    await loaded();
    await within(panel()).findByText('Narrating 1 of 3 chapters');
    const live = screen.getAllByRole('status').filter((n) => n.textContent?.includes('Narrating 1 of 3 chapters'));
    expect(live).toHaveLength(1);
    expect(panel().contains(live[0])).toBe(true);
  });

  it('asks about the TTS service again when the window regains focus', async () => {
    app({ '/api/studio/tts?lang=vi': { reachable: false, ffmpeg: true, voices: [] } });
    const bar = within(await screen.findByRole('contentinfo'));
    expect(await bar.findByText('TTS not reachable')).toBeTruthy();
        routeFetch({
      '/api/info': { name: 'audiobook', version: 't', mode: 'studio' },
      '/api/studio/books/b1': book,
      '/api/studio/books/b1/narration': idle,
      '/api/studio/tts?lang=vi': ttsOk,
    });
    window.dispatchEvent(new Event('focus'));
    expect(await bar.findByText('TTS reachable')).toBeTruthy();
  });

  it('shows an unreachable TTS service in the header and the status bar, not as a blocking card', async () => {
    app({ '/api/studio/tts?lang=vi': { reachable: false, ffmpeg: true, voices: [] } });
    await loaded();
    expect(await within(panel()).findByText(/TTS service is not reachable/)).toBeTruthy();
    expect(within(screen.getByRole('contentinfo')).getByText('TTS not reachable')).toBeTruthy();
    expect(within(panel()).getByRole('combobox', { name: 'Narrator voice' })).toBeTruthy(); // the controls stay
  });

  it('reports the status bar: Studio ready, TTS reachable and the shortcut', async () => {
    app();
    const bar = within(await screen.findByRole('contentinfo'));
    expect(await bar.findByText('Studio ready')).toBeTruthy();
    expect(await bar.findByText('TTS reachable')).toBeTruthy();
    expect(bar.getByRole('button', { name: /^(Ctrl|Cmd)\+J panel$/ })).toBeTruthy();
  });

  it('counts Problems (not excluded Chapters) and opens a Chapter from the list in one click', async () => {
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
    app({ '/api/studio/books/b1': { ...book, chapters: book.chapters.slice(0, 3) } });
    const tab = await screen.findByRole('tab', { name: 'Problems' });
    await userEvent.click(tab);
    expect(await screen.findByText('No problems found.')).toBeTruthy();
  });

  it('opens Problems from the status bar when the panel is closed', async () => {
    app({ '/api/studio/books/b1/narration': withProblems });
    await screen.findByRole('tab', { name: 'Problems 3' });
    await userEvent.click(screen.getByRole('button', { name: 'Close panel' }));
    await userEvent.click(await within(screen.getByRole('contentinfo')).findByRole('button', { name: '3 problems' }));
    expect(panel().hidden).toBe(false);
    expect(screen.getByRole('tab', { name: 'Problems 3' }).getAttribute('aria-selected')).toBe('true');
  });

  it('Ctrl+J toggles the panel, and stays quiet while a modal dialog is open', async () => {
    app();
    await screen.findByRole('tab', { name: 'Narration' });
    await userEvent.keyboard('{Control>}j{/Control}');
    expect(panel().hidden).toBe(true);
    const dialog = document.createElement('div');
    dialog.setAttribute('aria-modal', 'true');
    document.body.append(dialog);
    await userEvent.keyboard('{Control>}j{/Control}');
    expect(panel().hidden).toBe(true);
    dialog.remove();
    await userEvent.keyboard('{Control>}j{/Control}');
    expect(panel().hidden).toBe(false);
  });

  it('remembers height, tab and open state per Book across a reload', async () => {
    const first = app();
    const handle = await screen.findByRole('separator', { name: 'Resize panel' });
    handle.focus();
    await userEvent.keyboard('{ArrowUp}{ArrowUp}{ArrowUp}');
    await userEvent.click(screen.getByRole('tab', { name: /^Problems/ }));
    await waitFor(() => expect(stored().panel).toEqual({ height: 368, open: true, tab: 'problems' }));
    expect(stored().inspector).toBe('metadata'); // the other parts are intact
    first.unmount();
    app();
    expect(await screen.findByRole('tab', { name: /^Problems/ })).toBeTruthy();
    expect(screen.getByRole('tab', { name: /^Problems/ }).getAttribute('aria-selected')).toBe('true');
    expect(panel().style.height).toBe('368px');
  });

  it('keeps an unsaved voice choice while the panel is closed and reopened', async () => {
    app({ '/api/studio/books/b1': { ...book, voice: '' } });
    await loaded();
    const select = (await within(panel()).findByRole('combobox', { name: 'Narrator voice' })) as HTMLSelectElement;
    await within(panel()).findByRole('option', { name: /Hải Đăng/ });
    await userEvent.selectOptions(select, 'Hải Đăng');
    await userEvent.keyboard('{Control>}j{/Control}');
    await userEvent.keyboard('{Control>}j{/Control}');
    expect((screen.getByRole('combobox', { name: 'Narrator voice' }) as HTMLSelectElement).value).toBe('Hải Đăng');
  });

  it('gives the editor the whole column back when the panel is maximized and restored', async () => {
    app();
    await screen.findByRole('tab', { name: 'Narration' });
    await userEvent.click(screen.getByRole('button', { name: 'Maximize panel' }));
    expect(screen.getByRole('region', { name: 'Chapters', hidden: true })).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Restore panel size' }));
    expect(screen.getByRole('separator', { name: 'Resize panel' })).toBeTruthy();
  });

  describe('a running job from any tab or with the panel closed', () => {
    const bar = () => within(screen.getByRole('contentinfo'));

    it('opens the Narration tab from the status bar job button when the panel is on Problems', async () => {
      app({ '/api/studio/books/b1/narration': { ...running, chapters: [{ id: 'c1', state: 'failed', parts: 0, durationSeconds: 0, error: 'x' }] } });
      await loaded();
      await screen.findByRole('tab', { name: /^Narration/ });
      await userEvent.click(screen.getByRole('tab', { name: /^Problems/ }));
      expect(screen.getByRole('tab', { name: /^Problems/ }).getAttribute('aria-selected')).toBe('true');
      await userEvent.click(await bar().findByRole('button', { name: 'Show narration: narrating 1 of 3 chapters' }));
      expect(screen.getByRole('tab', { name: /^Narration/ }).getAttribute('aria-selected')).toBe('true');
      expect(stored().panel.tab).toBe('narration');
    });

    it('opens the closed panel on Narration, moves focus to its tab and keeps the stored height', async () => {
      localStorage.setItem('audiobook.studio.layout.b1', JSON.stringify({ panel: { height: 300, open: false, tab: 'problems' } }));
      app({ '/api/studio/books/b1/narration': running });
      await loaded();
      await userEvent.click(await bar().findByRole('button', { name: 'Show narration: narrating 1 of 3 chapters' }));
      expect(panel().hidden).toBe(false);
      const tab = screen.getByRole('tab', { name: /^Narration/ });
      expect(tab.getAttribute('aria-selected')).toBe('true');
      expect(document.activeElement).toBe(tab);
      expect(stored().panel).toMatchObject({ height: 300, open: true, tab: 'narration' });
    });

    it('never rewrites the saved layout on load', async () => {
      localStorage.setItem('audiobook.studio.layout.b1', JSON.stringify({ panel: { height: 300, open: false, tab: 'problems' } }));
      app({ '/api/studio/books/b1/narration': running });
      await loaded();
      await bar().findByRole('button', { name: 'Show narration: narrating 1 of 3 chapters' });
      expect(panel().hidden).toBe(true);
      expect(stored().panel).toEqual({ height: 300, open: false, tab: 'problems' });
    });

    it('pauses from the status bar with the panel closed, then hands focus to the panel toggle', async () => {
      let cancelled = false;
      app({
        '/api/studio/books/b1/narration': () => (cancelled ? { job: { ...running.job, state: 'cancelled' }, chapters: running.chapters } : running),
        'DELETE /api/studio/books/b1/narration': () => {
          cancelled = true;
          return 204;
        },
      });
      await loaded();
      await screen.findByRole('tab', { name: /^Narration/ });
      await userEvent.click(screen.getByRole('button', { name: 'Close panel' }));
      await userEvent.click(await bar().findByRole('button', { name: 'Pause narration' }));
      await waitFor(() => expect(bar().queryByRole('button', { name: 'Pause narration' })).toBeNull());
      expect(bar().queryByRole('button', { name: /^Show narration/ })).toBeNull();
      expect(document.activeElement).toBe(bar().getByRole('button', { name: /panel$/ }));
    });

    it('shows a failed pause as an alert and keeps the job and its Pause button', async () => {
      app({
        '/api/studio/books/b1/narration': running,
        'DELETE /api/studio/books/b1/narration': () => new Response(JSON.stringify({ error: 'engine busy' }), { status: 500 }),
      });
      await loaded();
      await userEvent.click(await bar().findByRole('button', { name: 'Pause narration' }));
      expect((await screen.findByRole('alert')).textContent).toContain('engine busy');
      const pause = bar().getByRole('button', { name: 'Pause narration' });
      expect(pause).toBeTruthy();
      expect(document.activeElement).toBe(pause);
    });

    it('offers no status bar controls when no job runs', async () => {
      app();
      await loaded();
      await screen.findByRole('tab', { name: /^Narration/ });
      expect(bar().queryByRole('button', { name: 'Pause narration' })).toBeNull();
      expect(bar().queryByRole('button', { name: /^Show narration/ })).toBeNull();
    });
  });

  describe('inline reasons in the Narration tab', () => {
    it('says why the controls are disabled while a job runs, and links it to them', async () => {
      app({ '/api/studio/books/b1/narration': running });
      await loaded();
      await loaded();
      const reason = await within(panel()).findByText('Narration is running');
      expect(within(panel()).getByRole('combobox', { name: 'Narrator voice' }).getAttribute('aria-describedby')).toBe(reason.id);
      expect(within(panel()).getByRole('slider', { name: 'Speed' }).getAttribute('aria-describedby')).toBe(reason.id);
      expect(within(panel()).getByRole('button', { name: 'Save voice' }).getAttribute('aria-describedby')).toBe(reason.id);
      expect(reason.getAttribute('role')).toBeNull();
    });

    it('says when every chapter is narrated and names that on the Narrate all button', async () => {
      const done = { job: null, chapters: ['c1', 'c2', 'c3', 'c4'].map((id) => ({ id, state: 'ready', parts: 1, durationSeconds: 5 })) };
      app({ '/api/studio/books/b1/narration': done });
      await loaded();
      await loaded();
      const reason = await within(panel()).findByText('All chapters are narrated');
      const button = within(panel()).getByRole('button', { name: 'Narrate all chapters' }) as HTMLButtonElement;
      expect(button.disabled).toBe(true);
      expect(button.getAttribute('aria-describedby')).toBe(reason.id);
    });

    it('shows no reason when there is something to narrate', async () => {
      app();
      await loaded();
      await loaded();
      await within(panel()).findByRole('button', { name: 'Narrate all chapters' });
      expect(within(panel()).queryByText('Narration is running')).toBeNull();
      expect(within(panel()).queryByText('All chapters are narrated')).toBeNull();
    });
  });
});
