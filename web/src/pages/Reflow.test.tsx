import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders, routeFetch } from '../test/helpers';
import { Reflow } from '../components/Reflow';
import type { useReflow } from '../hooks/useReflow';
import { choose, historyGo, openMenu, renderStudio } from '../test/studio';
import { findEditor, place, write } from '../test/editor';

beforeEach(() => {
  activateLocale('en');
  localStorage.clear();
  sessionStorage.clear();
});
afterEach(() => vi.unstubAllGlobals());

const VERSION = 'a'.repeat(64);
const chapter = (id: string, title: string, long = 1) => ({ id, title, excluded: false, paragraphCount: 2, characterCount: 1000, longParagraphCount: long });
const detail = (extra = {}) => ({
  id: 'b1', title: 'Dế Mèn', author: '', language: 'vi', voice: 'v', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: 3, createdAt: '', updatedAt: '1', undoSplit: false, undoReflow: false,
  chapters: [chapter('c1', 'Một'), chapter('c2', 'Hai'), chapter('c3', 'Ba', 0)],
  ...extra,
});
const found = (id: string, breaks = [1, 2], version = VERSION) => ({ chapter: id, version, long: 1, paragraphs: 2, breaks });
const sentence = (text: string) => ({ id: text, text });
const body = (id: string, version = VERSION) => ({
  id, title: 'T', excluded: false, headingTitle: false, version: `title.${version.slice(0, 16)}`,
  paragraphs: [{ kind: 'text', sentences: [sentence('Câu một.'), sentence('Câu hai.'), sentence('Câu ba.')] }, { kind: 'break', sentences: [] }],
});
const tts = { reachable: true, ffmpeg: true, voices: [{ id: 'v', name: 'v', gender: 'male', description: '', languages: ['vi'] }] };
const narration = (audio: string[] = []) => ({ job: null, chapters: audio.map((id) => ({ id, state: 'ready', parts: 1, durationSeconds: 1 })) });
const JOB = '/api/studio/books/b1/publish/job';
const running = { state: 'running', filesDone: 0, filesTotal: 1, bytesDone: 0, bytesTotal: 1 };
const refuse = (status: number, error: string) => () => new Response(JSON.stringify({ error }), { status });

function page(routes: Record<string, unknown> = {}, path = '/books/b1') {
  const f = routeFetch({
    '/api/studio/publish': { configured: true, target: 'host' },
    [JOB]: { job: null },
    '/api/studio/tts?lang=vi': tts,
    '/api/studio/books/b1/narration': narration(['c2']),
    '/api/studio/books/b1': detail(),
    'POST /api/studio/books/b1/reflow/preview': { chapters: [found('c1'), found('c2', [1])] },
    'POST /api/studio/books/b1/reflow': { changed: 1 },
    'DELETE /api/studio/books/b1/reflow': { restored: 2, skipped: 1 },
    '/api/studio/books/b1/chapters/c1': body('c1'),
    '/api/studio/books/b1/chapters/c2': body('c2'),
    ...routes,
  });
  renderStudio(path);
  return f;
}
async function open(routes: Record<string, unknown> = {}) {
  const f = page(routes);
  await choose('Book actions', 'Reflow long paragraphs…');
  await screen.findByRole('checkbox', { name: 'Reflow Một' });
  return f;
}
const section = () => screen.queryByRole('region', { name: 'Reflow long paragraphs' });
const box = (name: string) => screen.getByRole('checkbox', { name }) as HTMLInputElement;
const applyButton = () => within(section()!).getByRole('button', { name: /^Reflow( \d+ chapters?)?$/ });
const marks = async () => screen.findAllByRole('button', { name: /^New paragraph/ });
const requests = (f: ReturnType<typeof routeFetch>, method: string, end: string) => f.mock.calls.filter(([u, i]) => (i?.method ?? 'GET') === method && String(u).endsWith(end));
const sent = (f: ReturnType<typeof routeFetch>) => JSON.parse(String(requests(f, 'POST', '/reflow').at(-1)?.[1]?.body));
const confirm = async (label: string) => userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: label }));
const reason = async (menu: string, item: string) => {
  const entry = (await openMenu(menu)).getByRole('menuitem', { name: new RegExp(item) });
  return entry.textContent;
};

describe('the preview', () => {
  it('says what changes, and leaves Chapters with audio unticked', async () => {
    await open();
    expect(screen.getByText('2 long paragraphs in 2 chapters become 5')).toBeTruthy();
    expect(box('Reflow Một').checked).toBe(true);
    expect(box('Reflow Hai').checked).toBe(false);
    expect(screen.getByText(/1 chapter has audio and starts unticked/)).toBeTruthy();
    expect(applyButton().textContent).toBe('Reflow 1 chapter');
    expect(await marks()).toHaveLength(2);
    expect(screen.getByRole('separator')).toBeTruthy();
  });

  it('takes a break out with a click and puts it back, and sends the rest', async () => {
    const f = await open();
    const [first] = await marks();
    await userEvent.click(first);
    expect(first.isConnected ? first : (await marks())[0]).toBeTruthy();
    await waitFor(() => expect(screen.getAllByRole('button', { name: /New paragraph/ }).map((b) => b.getAttribute('aria-pressed'))).toEqual(['false', 'true']));
    expect(screen.getByText('2 long paragraphs in 2 chapters become 4')).toBeTruthy();
    expect(document.activeElement?.getAttribute('data-break')).toBe('1');
    await userEvent.click(document.activeElement as HTMLElement);
    await waitFor(() => expect(screen.getByText('2 long paragraphs in 2 chapters become 5')).toBeTruthy());
    await userEvent.click(document.activeElement as HTMLElement);

    await userEvent.click(box('Reflow Hai'));
    await userEvent.click(applyButton());
    expect(screen.getByRole('alertdialog').textContent).toContain('The audio of 1 chapter becomes outdated.');
    await confirm('Reflow');
    expect(await screen.findByText('Reflowed 1 chapter.')).toBeTruthy();
    expect(sent(f).chapters).toEqual([{ chapter: 'c1', version: VERSION, breaks: [2] }, { chapter: 'c2', version: VERSION, breaks: [1] }]);
    // The Book and the preview are asked for again, and the choices are forgotten.
    await waitFor(() => expect(requests(f, 'POST', '/preview').length).toBeGreaterThan(1));
    expect(sessionStorage.getItem('audiobook.reflowChoices.b1')).toBe('{}');
    expect(screen.queryByText(/choices made there were dropped/)).toBeNull();
  });

  it('keeps the choices while the page is closed, and drops those of a changed text', async () => {
    let version = VERSION;
    await open({ 'POST /api/studio/books/b1/reflow/preview': () => ({ chapters: [found('c1', [1, 2], version), found('c2', [1])] }) });
    await userEvent.click(box('Reflow Một'));
    await userEvent.click(within(section()!).getByRole('button', { name: 'Back' }));
    expect(section()).toBeNull();
    await choose('Book actions', 'Reflow long paragraphs…');
    expect((await screen.findByRole<HTMLInputElement>('checkbox', { name: 'Reflow Một' })).checked).toBe(false);
    await historyGo(-1);
    expect(section()).toBeNull();
    version = 'b'.repeat(64);
    await historyGo(1);
    expect(await screen.findByText('The text of 1 chapter changed, so the choices made there were dropped.')).toBeTruthy();
    await waitFor(() => expect(box('Reflow Một').checked).toBe(true));
  });

  it('loads the preview again when a Chapter it shows has another text', async () => {
    let now = 'b'.repeat(64);
    const f = await open({
      'POST /api/studio/books/b1/reflow/preview': () => ({ chapters: [found('c1', [1, 2], now)] }),
      '/api/studio/books/b1/chapters/c1': () => {
        const text = body('c1', 'c'.repeat(64));
        now = 'c'.repeat(64);
        return text;
      },
    });
    expect(await marks()).toHaveLength(2);
    expect(requests(f, 'POST', '/preview')).toHaveLength(2);
  });

  // The server may have applied a Reflow whose answer never arrived.
  it('asks again after a failed command, and says why it failed', async () => {
    const f = await open({ 'POST /api/studio/books/b1/reflow': () => Promise.reject(new TypeError('Failed to fetch')) });
    const books = requests(f, 'GET', '/books/b1').length;
    await userEvent.click(applyButton());
    await confirm('Reflow');
    expect((await screen.findByRole('alert')).textContent).toBe('Failed to fetch');
    await waitFor(() => expect(requests(f, 'POST', '/preview').length).toBeGreaterThan(1));
    expect(requests(f, 'GET', '/books/b1').length).toBeGreaterThan(books);
    expect(box('Reflow Một').checked).toBe(true);
  });

  it('runs nothing while no Chapter is ticked', async () => {
    const f = await open();
    await userEvent.click(box('Reflow Một'));
    expect(screen.getByText('Tick at least one chapter to reflow.')).toBeTruthy();
    await userEvent.click(applyButton());
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(requests(f, 'POST', '/reflow')).toHaveLength(0);
  });

  // The browser's Forward button brings the page back without the command's save.
  it('saves typed text before it applies, and does nothing when that fails', async () => {
    let refused = false;
    const f = page(
      {
        'PUT /api/studio/books/b1/chapters/c1/text': () => (refused ? refuse(400, 'no')() : body('c1')),
      },
      '/books/b1/chapters/c1'
    );
    const editor = await findEditor();
    await choose('Book actions', 'Reflow long paragraphs…');
    await screen.findByRole('checkbox', { name: 'Reflow Một' });
    await historyGo(-1);
    refused = true;
    place(editor, 0);
    write(editor, ' Thêm.');
    await historyGo(1);
    await screen.findByRole('checkbox', { name: 'Reflow Một' });
    await userEvent.click(applyButton());
    await confirm('Reflow');
    expect(await screen.findByText(/is not saved, so nothing was done/)).toBeTruthy();
    expect(requests(f, 'POST', '/reflow')).toHaveLength(0);
  });

  it('asks about a Publish again when the page opens', async () => {
    let job: unknown = null;
    page({ [JOB]: () => ({ job }) });
    await openMenu('Book actions');
    job = running;
    await userEvent.click(screen.getByRole('menuitem', { name: 'Reflow long paragraphs…' }));
    expect(await screen.findByText('A publish is running')).toBeTruthy();
  });

  it('learns of a publish started elsewhere when the command is refused for it', async () => {
    let job: unknown = null;
    await open({
      [JOB]: () => ({ job }),
      'POST /api/studio/books/b1/reflow': () => {
        job = running;
        return refuse(409, 'a publish of this book is running')();
      },
    });
    await userEvent.click(applyButton());
    await confirm('Reflow');
    expect(await screen.findByText('A publish is running')).toBeTruthy();
  });

  it('says when an earlier Reflow can no longer be undone', async () => {
    await open({ '/api/studio/books/b1': detail({ undoReflow: true }) });
    await userEvent.click(applyButton());
    expect(screen.getByRole('alertdialog').textContent).toContain('The reflow before this one can then no longer be undone.');
  });

  it('says nothing about an earlier Reflow when there is none', async () => {
    await open();
    await userEvent.click(applyButton());
    expect(screen.getByRole('alertdialog').textContent).not.toContain('before this one');
  });

  it('asks for a break when every one of the ticked Chapter is taken out', async () => {
    await open({ 'POST /api/studio/books/b1/reflow/preview': { chapters: [found('c1', [1])] } });
    expect(screen.getByText('1 long paragraph in 1 chapter becomes 2')).toBeTruthy();
    await userEvent.click((await marks())[0]);
    expect(await screen.findByText('Keep at least one break to reflow.')).toBeTruthy();
  });

  // On the text itself the arrow keys scroll; only on a mark do they move from mark to mark.
  it('leaves the keys to the text when it has the focus', async () => {
    await open();
    const [first] = await marks();
    const text = screen.getByRole('group', { name: 'Chapter after the reflow' });
    text.focus();
    await userEvent.keyboard('{ArrowDown}{End}');
    expect(document.activeElement).toBe(text);
    expect(first.getAttribute('tabindex')).toBe('0');
  });

  it('does not show what went wrong with one Chapter under another', async () => {
    let answer = (_: unknown) => {};
    await open({
      '/api/studio/books/b1/chapters/c1': refuse(500, 'broken file'),
      '/api/studio/books/b1/chapters/c2': () => new Promise((r) => (answer = r)),
    });
    expect((await screen.findByRole('alert')).textContent).toContain('broken file');
    box('Reflow Hai').focus();
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
    answer(body('c2'));
    expect(await marks()).toHaveLength(1);
  });

  // The Preview of a Chapter stays behind the page.
  it('loads an open Preview again after a Reflow and after its undo', async () => {
    const f = page(
      {
        '/api/studio/books/b1': detail({ undoReflow: true }),
        '/api/studio/books/b1/chapters/c1/preview': { state: 'none', parts: [], sentences: [], durationSeconds: 0 },
      },
      '/books/b1/preview/c1'
    );
    await screen.findByText('This chapter has no audio yet.');
    const loads = () => [requests(f, 'GET', '/chapters/c1').length, requests(f, 'GET', '/chapters/c1/preview').length];
    await choose('Book actions', 'Reflow long paragraphs…');
    await marks();
    let before = loads();
    await userEvent.click(applyButton());
    await confirm('Reflow');
    await screen.findByText('Reflowed 1 chapter.');
    await waitFor(() => expect(loads()[1]).toBeGreaterThan(before[1]));
    expect(loads()[0]).toBeGreaterThan(before[0]);
    before = loads();
    await userEvent.click(screen.getByRole('button', { name: 'Undo reflow' }));
    await confirm('Undo');
    await screen.findByText(/Restored 2 chapters/);
    await waitFor(() => expect(loads()[1]).toBeGreaterThan(before[1]));
  });

  it('offers to try a preview again that failed', async () => {
    let fail = true;
    page({ 'POST /api/studio/books/b1/reflow/preview': () => (fail ? new Response(JSON.stringify({ error: 'disk trouble' }), { status: 500 }) : { chapters: [] }) });
    await choose('Book actions', 'Reflow long paragraphs…');
    expect((await screen.findByRole('alert')).textContent).toContain('disk trouble');
    fail = false;
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('No paragraph is long.')).toBeTruthy();
    // Nothing to run, so no button and no reason for one.
    expect(screen.queryByRole('button', { name: 'Reflow' })).toBeNull();
    expect(screen.queryByText('Tick at least one chapter to reflow.')).toBeNull();
  });

  it('is worked through with the keyboard', async () => {
    await open();
    await marks();
    box('Reflow Một').focus();
    await userEvent.keyboard('{ArrowDown} ');
    expect(document.activeElement).toBe(box('Reflow Hai'));
    expect(box('Reflow Hai').checked).toBe(true);
    await userEvent.keyboard('{ArrowUp}');
    const [first, second] = await marks();
    first.focus();
    await userEvent.keyboard('{ArrowDown}');
    expect(document.activeElement).toBe(second);
    await userEvent.keyboard(' ');
    await waitFor(() => expect(document.activeElement?.getAttribute('aria-pressed')).toBe('false'));
    await userEvent.keyboard('{Home}');
    expect(document.activeElement?.getAttribute('data-break')).toBe('1');
    await userEvent.keyboard('{Escape}');
    expect(section()).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Book actions' }));
  });
});

describe('after the page was left', () => {
  it('says nothing at the next visit of a command that ended while it was closed', async () => {
    let answer = (_: unknown) => {};
    const f = await open({ 'POST /api/studio/books/b1/reflow': () => new Promise((r) => (answer = r)) });
    await userEvent.click(applyButton());
    await confirm('Reflow');
    await waitFor(() => expect(requests(f, 'POST', '/reflow')).toHaveLength(1));
    await userEvent.click(within(section()!).getByRole('button', { name: 'Back' }));
    const asked = requests(f, 'GET', '/books/b1').length;
    answer({ changed: 1 });
    await waitFor(() => expect(requests(f, 'GET', '/books/b1').length).toBeGreaterThan(asked));
    await choose('Book actions', 'Reflow long paragraphs…');
    await screen.findByRole('checkbox', { name: 'Reflow Một' });
    expect(screen.queryByText('Reflowed 1 chapter.')).toBeNull();
  });

  // The drawer stays open behind the Reflow page, and a Reflow does not change the Book's own record.
  it('asks the open Publish and Export panels again after a Reflow', async () => {
    for (const [tab, end] of [
      ['Publish', '/books/b1/publish'],
      ['Publish', '/publish/readiness'],
      ['Export', '/export/check'],
    ]) {
      cleanup();
      const f = page({
        '/api/studio/books/b1/publish': { state: 'published', target: 'host', job: null },
        '/api/studio/books/b1/publish/readiness': { included: 3, ready: 3, textOnly: 0, narratedText: 3, readyText: 3, earlierVoice: 0, lose: { count: 0, chapters: [], key: '' }, files: 1, filesWithAllAudio: 1, maxFiles: 10, overLimit: '', overLimitLater: '' },
        '/api/studio/books/b1/export/check': { includeExcluded: false, chapters: 3, warnings: [] },
      });
      // Only the browser's Forward brings the page back over an open drawer; the menu closes the drawer.
      await choose('Book actions', 'Reflow long paragraphs…');
      await userEvent.click(within(section()!).getByRole('button', { name: 'Back' }));
      await choose('Book actions', tab);
      await waitFor(() => expect(requests(f, 'GET', end).length).toBeGreaterThan(0));
      await historyGo(1);
      await screen.findByRole('checkbox', { name: 'Reflow Một' });
      const before = requests(f, 'GET', end).length;
      await userEvent.click(applyButton());
      await confirm('Reflow');
      await waitFor(() => expect(requests(f, 'GET', end).length, tab).toBeGreaterThan(before));
    }
  });
});

describe('undo', () => {
  it('is offered in the Book menu and on the page, and says what was left alone', async () => {
    const f = page({ '/api/studio/books/b1': detail({ undoReflow: true }) });
    await choose('Book actions', 'Undo reflow…');
    await confirm('Undo');
    expect(await screen.findByText('Restored 2 chapters. 1 chapter had changed since and was left alone.')).toBeTruthy();
    expect(requests(f, 'DELETE', '/reflow')).toHaveLength(1);
    await userEvent.click(screen.getByRole('button', { name: 'Undo reflow' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Cancel' }));
    expect(requests(f, 'DELETE', '/reflow')).toHaveLength(1);
  });
});

// A command can be held back between the choice in the menu and the page, while typed text is being saved.
describe('a page opened for Undo while it cannot run', () => {
  it('asks nothing', () => {
    const reflow = { chapters: [], choices: {}, loading: false, error: '', busy: false, notice: '', dropped: 0 } as unknown as ReturnType<typeof useReflow>;
    const show = (blocked: string) =>
      renderWithProviders(<Reflow bookId="b1" reflow={reflow} titleOf={() => ''} hasAudio={() => false} canUndo blocked={blocked} askUndo onAsked={() => {}} onClose={() => {}} />);
    show('Narration is running');
    expect(screen.queryByRole('alertdialog')).toBeNull();
    cleanup();
    show('');
    expect(screen.getByRole('alertdialog')).toBeTruthy();
  });
});

describe('the foot of the page', () => {
  it('gives no reason when there is no command to hold back', () => {
    const reflow = { chapters: [], choices: {}, loading: false, error: '', busy: false, notice: '', dropped: 0 } as unknown as ReturnType<typeof useReflow>;
    renderWithProviders(<Reflow bookId="b1" reflow={reflow} titleOf={() => ''} hasAudio={() => false} canUndo={false} blocked="Narration is running" askUndo={false} onAsked={() => {}} onClose={() => {}} />);
    expect(screen.queryByText('Narration is running')).toBeNull();
  });
});

describe('where it is offered', () => {
  it('is off with a reason when no paragraph is long', async () => {
    page({ '/api/studio/books/b1': detail({ chapters: [chapter('c1', 'Một', 0)] }) });
    expect(await reason('Book actions', 'Reflow long paragraphs')).toContain('No paragraph is long');
  });

  it('is off while a Narration Job runs', async () => {
    page({ '/api/studio/books/b1': detail({ undoReflow: true }), '/api/studio/books/b1/narration': { job: { state: 'running', bookId: 'b1' }, chapters: [] } });
    await screen.findByRole('button', { name: 'Pause' });
    expect(await reason('Book actions', 'Reflow long paragraphs')).toContain('Narration is running');
    expect(screen.getByRole('menuitem', { name: /Undo reflow/ }).textContent).toContain('Narration is running');
  });

  it('is off while a Publish runs, also on the page that is open', async () => {
    const f = page({ [JOB]: { job: running } });
    await waitFor(() => expect(requests(f, 'GET', '/publish/job').length).toBeGreaterThan(0));
    expect(await reason('Book actions', 'Reflow long paragraphs')).toContain('A publish is running');
    cleanup();
    page({ [JOB]: { job: running } }, { pathname: '/books/b1', state: { reflow: '' } } as unknown as string);
    await screen.findByRole('checkbox', { name: 'Reflow Một' });
    await waitFor(() => expect(applyButton().getAttribute('aria-disabled')).toBe('true'));
    expect(screen.getByText('A publish is running')).toBeTruthy();
    // Comparing a published Book with the last publish reads every Chapter: the page never asks for that.
    expect(requests(f, 'GET', '/books/b1/publish')).toHaveLength(0);
  });

  it('stays off when a request fails, and is on again when the publish ends', async () => {
    let answer: () => unknown = () => ({ job: running });
    const f = page({ [JOB]: () => answer() }, { pathname: '/books/b1', state: { reflow: '' } } as unknown as string);
    expect(await screen.findByText('A publish is running')).toBeTruthy();
    answer = refuse(500, 'away');
    const asked = requests(f, 'GET', '/publish/job').length;
    await waitFor(() => expect(requests(f, 'GET', '/publish/job').length).toBeGreaterThan(asked + 1), { timeout: 4000 });
    expect(screen.getByText('A publish is running')).toBeTruthy();
    answer = () => ({ job: null });
    await waitFor(() => expect(applyButton().getAttribute('aria-disabled')).toBe('false'), { timeout: 3000 });
  });

  it('is off as soon as a Publish starts in the open drawer, also when the next status fails', async () => {
    let started = false;
    page({
      [JOB]: () => ({ job: started ? running : null }),
      '/api/studio/books/b1/publish': () => (started ? refuse(500, 'away')() : { state: 'none', target: 'host', job: null }),
      'POST /api/studio/books/b1/publish': () => {
        started = true;
        return { started: true };
      },
      '/api/studio/books/b1/publish/readiness': { included: 3, ready: 3, textOnly: 0, narratedText: 3, readyText: 3, earlierVoice: 0, lose: { count: 0, chapters: [], key: '' }, files: 1, filesWithAllAudio: 1, maxFiles: 10, overLimit: '', overLimitLater: '' },
    });
    await choose('Book actions', 'Publish');
    await userEvent.click(await screen.findByRole('button', { name: 'Publish' }));
    await waitFor(() => expect(started).toBe(true));
    expect(await reason('Book actions', 'Reflow long paragraphs')).toContain('A publish is running');
  });

  it('does not ask to confirm an Undo that cannot run', async () => {
    page({ '/api/studio/books/b1': detail({ undoReflow: true }), '/api/studio/books/b1/narration': refuse(500, 'no status') });
    await waitFor(async () => expect(await reason('Book actions', 'Undo reflow')).toContain('no status'));
    cleanup();
    page({ '/api/studio/books/b1': detail({ undoReflow: true }), '/api/studio/books/b1/narration': refuse(500, 'no status') }, { pathname: '/books/b1', state: { reflow: '' } } as unknown as string);
    expect(await screen.findByRole('button', { name: 'Undo reflow' })).toHaveProperty('ariaDisabled', 'true');
    expect(screen.queryByRole('alertdialog')).toBeNull();
  });

  it('covers one Chapter from its menu', async () => {
    const f = page({ 'POST /api/studio/books/b1/reflow/preview': { chapters: [found('c1')] } }, '/books/b1/chapters/c1');
    await findEditor();
    await choose('Chapter actions', 'Reflow long paragraphs…');
    await screen.findByRole('checkbox', { name: 'Reflow Một' });
    expect(JSON.parse(String(requests(f, 'POST', '/preview')[0][1]?.body))).toEqual({ chapters: ['c1'] });
    // The open tab of the Chapter behind the page loads the new paragraphs.
    await marks();
    const loads = () => requests(f, 'GET', '/chapters/c1').length;
    const before = loads();
    await userEvent.click(applyButton());
    await confirm('Reflow');
    await waitFor(() => expect(loads()).toBeGreaterThan(before));
  });

  it('saves what was typed before "/reflow" opens the preview', async () => {
    const calls: string[] = [];
    const f = page(
      {
        'PUT /api/studio/books/b1/chapters/c1/text': () => {
          calls.push('save');
          return body('c1', 'd'.repeat(64));
        },
        'POST /api/studio/books/b1/reflow/preview': () => {
          calls.push('preview');
          return { chapters: [] };
        },
      },
      '/books/b1/chapters/c1'
    );
    const editor = await findEditor();
    place(editor, 0);
    write(editor, ' Thêm. /reflow');
    await userEvent.click(await screen.findByRole('option', { name: /Reflow long paragraphs/ }));
    expect(await screen.findByText('No paragraph is long.')).toBeTruthy();
    expect(calls).toEqual(['save', 'preview']);
    expect(String(requests(f, 'PUT', '/text')[0][1]?.body)).not.toContain('/reflow');
  });

  it('does nothing while typed text cannot be saved', async () => {
    const f = page({ 'PUT /api/studio/books/b1/chapters/c1/text': refuse(400, 'no') }, '/books/b1/chapters/c1');
    const editor = await findEditor();
    place(editor, 0);
    write(editor, ' Thêm.');
    await choose('Book actions', 'Reflow long paragraphs…');
    expect(await screen.findByText(/is not saved, so nothing was done/)).toBeTruthy();
    expect(section()).toBeNull();
    expect(requests(f, 'POST', '/preview')).toHaveLength(0);
  });
});
