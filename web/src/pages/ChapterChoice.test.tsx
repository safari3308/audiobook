import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { FakeAudio } from '../test/fakeAudio';
import { FakeEventSource } from '../test/fakeEventSource';
import { routeFetch } from '../test/helpers';
import { choose, openMenu, renderStudio } from '../test/studio';

const stat = (id: string, title: string, extra = {}) => ({ id, title, excluded: false, paragraphCount: 1, characterCount: 10, ...extra });
const textOnly = { excluded: true, textOnly: true };
const chapters = [
  stat('c1', 'Chương 1'),
  stat('c2', 'Lời tựa', textOnly),
  stat('c3', 'Chương 2'),
  stat('c4', 'Mục Lục', { excluded: true }),
];
const detail = {
  id: 'b1', title: 'Dế Mèn', author: '', language: 'vi', voice: 'v', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: 4, createdAt: '', updatedAt: '1', chapters,
};
const open = (id: string, title: string, extra = {}) => ({
  id, title, excluded: false, version: '1', headingTitle: false,
  paragraphs: [{ kind: 'text', sentences: [{ id: `${id}-s1`, text: `Đoạn của ${title}.` }] }],
  ...extra,
});
const ready = { state: 'ready', durationSeconds: 4, parts: [{ index: 1, durationSeconds: 4 }], sentences: [{ id: 'c1-s1', start: 0, end: 4 }] };

beforeEach(() => {
  localStorage.clear();
  activateLocale('en');
  FakeAudio.instances = [];
  vi.stubGlobal('Audio', FakeAudio);
  vi.stubGlobal('EventSource', FakeEventSource);
  vi.stubGlobal('caches', undefined);
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => vi.unstubAllGlobals());

function app(route = '/books/b1', routes: Record<string, unknown> = {}) {
  const patches: string[] = [];
  const patch = (init?: RequestInit) => {
    patches.push(String(init?.body));
    return 204;
  };
  routeFetch({
    '/api/studio/books/b1': detail,
    '/api/studio/books/b1/narration': { job: null, chapters: [{ id: 'c2', state: 'ready', parts: 1, durationSeconds: 4 }] },
    '/api/studio/tts?lang=vi': { reachable: true, ffmpeg: true, voices: [{ id: 'v', name: 'V', gender: 'male', description: '', languages: ['vi'] }] },
    '/api/studio/books/b1/chapters/c1': open('c1', 'Chương 1'),
    '/api/studio/books/b1/chapters/c2': open('c2', 'Lời tựa', textOnly),
    '/api/studio/books/b1/chapters/c3': open('c3', 'Chương 2'),
    '/api/studio/books/b1/chapters/c1/preview': ready,
    '/api/studio/books/b1/chapters/c2/preview': { ...ready, sentences: [{ id: 'c2-s1', start: 0, end: 4 }] }, // audio still on disk
    '/api/studio/books/b1/chapters/c3/preview': ready,
    'PATCH /api/studio/books/b1/chapters': patch,
    'PATCH /api/studio/books/b1/chapters/c1': patch,
    ...routes,
  });
  renderStudio(route);
  return patches;
}

const row = (title: string) => within(screen.getByRole('link', { name: title }).closest('[role="listitem"]') as HTMLElement);

describe('the choice per Chapter', () => {
  it('is shown on the row and set from its menu, where the current one does nothing', async () => {
    const patches = app();
    expect((await screen.findByRole('link', { name: 'Lời tựa' })).getAttribute('title')).toBe('Lời tựa\nText only');
    expect(row('Lời tựa').getByText('Text only')).toBeTruthy();
    expect(row('Mục Lục').getByText('Leave out')).toBeTruthy();

    const menu = await openMenu('Actions for Chương 1');
    expect(menu.getByRole('menuitem', { name: /^Set to Narrate/ }).textContent).toContain('Current choice');
    await userEvent.click(menu.getByRole('menuitem', { name: 'Set to Text only' }));
    await waitFor(() => expect(patches).toEqual(['{"ids":["c1"],"choice":"text"}']));
    await choose('Actions for Lời tựa', 'Set to Narrate');
    await waitFor(() => expect(patches[1]).toBe('{"ids":["c2"],"choice":"narrate"}'));
  });

  it('is set for many Chapters at once, and narrating skips those not set to Narrate', async () => {
    const patches = app();
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select Chương 1' }));
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select Lời tựa' }));
    expect(screen.getByText('Chapters not set to Narrate are skipped when narrating: 1')).toBeTruthy();
    await choose('More actions for the selected chapters', 'Set to Text only');
    await waitFor(() => expect(patches).toEqual(['{"ids":["c1","c2"],"choice":"text"}']));
  });

  it('filters the Chapters set to Text only', async () => {
    app();
    await screen.findByRole('link', { name: 'Chương 1' });
    await choose('Filter chapters', 'Text only');
    expect(within(screen.getByRole('list', { name: 'Chapters' })).getAllByRole('link').map((a) => a.textContent)).toEqual(['Lời tựa']);
  });

  it('is said above the text of a Chapter that is not narrated, which cannot be narrated', async () => {
    app('/books/b1/chapters/c2');
    expect(await screen.findByText('Text only: published, not narrated.')).toBeTruthy();
    const toolbar = within(screen.getByRole('toolbar', { name: 'Chapter' }));
    expect(toolbar.getByRole('button', { name: 'Narrate again' }).getAttribute('aria-disabled')).toBe('true');
  });

  it('previews a Text only Chapter as a page to read, also when it has audio', async () => {
    app('/books/b1/preview/c2');
    expect(await screen.findByText('Đoạn của Lời tựa.')).toBeTruthy();
    expect(screen.getAllByText('Text only').length).toBeGreaterThan(1); // the row and the Preview
    expect(screen.queryByRole('button', { name: 'Play' })).toBeNull();
    expect(document.querySelector('[data-active]')).toBeNull(); // nothing is being read
    // Chapter links go through what is published.
    expect(screen.getByRole('link', { name: /Previous chapter/ }).getAttribute('href')).toBe('/books/b1/preview/c1');
    expect(screen.getByRole('link', { name: /Next chapter/ }).getAttribute('href')).toBe('/books/b1/preview/c3');
  });

  it('plays past a Text only Chapter in the Preview, as Hosting does', async () => {
    app('/books/b1/preview/c1');
    await userEvent.click(await screen.findByRole('button', { name: 'Next chapter' }));
    expect(await screen.findByText('Đoạn của Chương 2.')).toBeTruthy();
  });

  it('dims the editor tab of a left out Chapter only, not of a Text only one', async () => {
    app('/books/b1/chapters/c2', { '/api/studio/books/b1/chapters/c4': open('c4', 'Mục Lục', { excluded: true }) });
    const tab = async (name: string) => (await screen.findByRole('tab', { name })).parentElement!.className;
    expect(await tab('Lời tựa')).not.toContain('opacity-60');
    await userEvent.click(screen.getByRole('link', { name: 'Mục Lục' }));
    expect(await tab('Mục Lục')).toContain('opacity-60');
  });

  /** The Book as the server has it, with the choices changed from the sidebar. */
  function changing() {
    const choices = new Map<string, object>([['c2', textOnly], ['c4', { excluded: true }]]);
    return {
      '/api/studio/books/b1': () => ({ ...detail, chapters: chapters.map((c) => stat(c.id, c.title, choices.get(c.id) ?? {})) }),
      'PATCH /api/studio/books/b1/chapters': (init?: RequestInit) => {
        const { ids, choice } = JSON.parse(String(init?.body));
        for (const id of ids) choices.set(id, choice === 'text' ? textOnly : { excluded: choice === 'leaveOut' });
        return 204;
      },
    };
  }

  it('follows a choice changed in the sidebar in an open Preview, and stops the audio', async () => {
    app('/books/b1/preview/c1', changing());
    await userEvent.click(await screen.findByRole('button', { name: 'Play' }));
    const audio = () => FakeAudio.instances.filter((a) => a.src !== '');
    await waitFor(() => expect(audio().some((a) => !a.paused)).toBe(true));

    await choose('Actions for Chương 1', 'Set to Text only');
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Pause' })).toBeNull());
    expect(audio()).toHaveLength(0);
    expect(FakeAudio.instances.every((a) => a.paused)).toBe(true);

    // Narrate again: the player comes back, and waits for Play.
    await choose('Actions for Chương 1', 'Set to Narrate');
    await screen.findByRole('button', { name: 'Play' });
    await act(async () => { await new Promise((r) => setTimeout(r, 50)); });
    expect(FakeAudio.instances.every((a) => a.paused)).toBe(true);
  });

  it('follows the choice of a neighbour in an open Preview', async () => {
    app('/books/b1/preview/c1', changing());
    const next = () => screen.getByRole('link', { name: /Next chapter/ }).getAttribute('href');
    await screen.findByRole('button', { name: 'Play' });
    expect(next()).toBe('/books/b1/preview/c2');
    await choose('Actions for Lời tựa', 'Set to Leave out');
    await waitFor(() => expect(next()).toBe('/books/b1/preview/c3'));
  });

  it('asks for no audio of a Text only Chapter whose text arrives after its audio data', async () => {
    app('/books/b1');
    const routed = vi.mocked(fetch).getMockImplementation()!;
    let arrive: () => void = () => {};
    const late = new Promise<void>((r) => (arrive = r));
    vi.mocked(fetch).mockImplementation(async (input, init) => {
      if (String(input) === '/api/studio/books/b1/chapters/c2') await late;
      return routed(input, init);
    });
    await userEvent.click(await screen.findByRole('link', { name: 'Lời tựa' }));
    await choose('Book actions', 'Preview');
    await act(async () => { await new Promise((r) => setTimeout(r, 50)); });
    expect(FakeAudio.instances.every((a) => a.src === '')).toBe(true);
    await act(async () => arrive());
  });

  it('proposes Text only for a front page with real text, unticked', async () => {
    const scan = {
      chapters: [], first: { id: '', heading: '' },
      front: {
        pages: [
          { id: 'c1', kind: 'information', snippet: 'Lời người dịch', prose: true },
          { id: 'c3', kind: 'contents', snippet: 'Chương 1' },
        ],
        details: [],
      },
    };
    const two = [stat('c1', 'Lời người dịch'), stat('c3', 'Mục lục'), stat('c5', 'Chương 1')];
    const patches = app('/books/b1', { '/api/studio/books/b1': { ...detail, chapters: two }, 'POST /api/studio/books/b1/scan': scan });
    await userEvent.click(await screen.findByRole('button', { name: 'Review' }));
    const section = within(screen.getByRole('region', { name: 'Front pages' }));
    const prose = section.getByRole('checkbox', { name: /Set “Lời người dịch” to Text only/ }) as HTMLInputElement;
    expect(prose.checked).toBe(false);
    expect((section.getByRole('checkbox', { name: /Set “Mục lục” to Leave out/ }) as HTMLInputElement).checked).toBe(true);
    await userEvent.click(prose);
    await userEvent.click(section.getByRole('button', { name: 'Apply' }));
    await waitFor(() =>
      expect(patches).toEqual([
        '{"ids":["c3"],"choice":"leaveOut","openingPages":true}',
        '{"ids":["c1"],"choice":"text","openingPages":true}',
      ])
    );
  });

  it('is named in Vietnamese', async () => {
    activateLocale('vi');
    app();
    expect(row((await screen.findByRole('link', { name: 'Lời tựa' })).textContent as string).getByText('Chỉ có chữ')).toBeTruthy();
    expect(row('Mục Lục').getByText('Bỏ ra')).toBeTruthy();
  });
});
