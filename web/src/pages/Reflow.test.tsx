import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { routeFetch } from '../test/helpers';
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
const refuse = (status: number, error: string) => () => new Response(JSON.stringify({ error }), { status });

function page(routes: Record<string, unknown> = {}, path = '/books/b1') {
  const f = routeFetch({
    '/api/studio/publish': { configured: true, target: 'host' },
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
    page({ '/api/studio/books/b1/publish': () => ({ state: 'none', target: '', job }) });
    await openMenu('Book actions');
    job = { state: 'running', filesDone: 0, filesTotal: 1 };
    await userEvent.click(screen.getByRole('menuitem', { name: 'Reflow long paragraphs…' }));
    expect(await screen.findByText('A publish is running')).toBeTruthy();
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
    const f = page({ '/api/studio/books/b1/publish': { state: 'none', target: '', job: { state: 'running', filesDone: 0, filesTotal: 1 } } });
    await waitFor(() => expect(requests(f, 'GET', '/publish').length).toBeGreaterThan(0));
    expect(await reason('Book actions', 'Reflow long paragraphs')).toContain('A publish is running');
    cleanup();
    page({ '/api/studio/books/b1/publish': { state: 'none', target: '', job: { state: 'running', filesDone: 0, filesTotal: 1 } } }, { pathname: '/books/b1', state: { reflow: '' } } as unknown as string);
    await screen.findByRole('checkbox', { name: 'Reflow Một' });
    await waitFor(() => expect(applyButton().getAttribute('aria-disabled')).toBe('true'));
    expect(screen.getByText('A publish is running')).toBeTruthy();
  });

  it('does not ask for a publish status without a Hosting', async () => {
    const f = page({ '/api/studio/publish': { configured: false, target: '' } });
    await waitFor(() => expect(requests(f, 'GET', '/api/studio/publish')).toHaveLength(1));
    expect(requests(f, 'GET', '/books/b1/publish')).toHaveLength(0);
  });

  it('is on again when the publish ends', async () => {
    let job: unknown = { state: 'running', filesDone: 0, filesTotal: 1 };
    page({ '/api/studio/books/b1/publish': () => ({ state: 'none', target: '', job }) }, { pathname: '/books/b1', state: { reflow: '' } } as unknown as string);
    expect(await screen.findByText('A publish is running')).toBeTruthy();
    job = null;
    await waitFor(() => expect(applyButton().getAttribute('aria-disabled')).toBe('false'), { timeout: 3000 });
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
