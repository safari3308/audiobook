import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { routeFetch } from '../test/helpers';
import { choose, openMenu, renderStudio } from '../test/studio';

beforeEach(() => {
  activateLocale('en');
  localStorage.clear();
  sessionStorage.clear();
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const stat = (id: string, title: string, extra = {}) => ({ id, title, excluded: false, paragraphCount: 2, characterCount: 100, ...extra });
const intro = stat('c0', 'Giới thiệu', { kind: 'introduction' });
const detail = (chapters: unknown[], extra = {}) => ({
  id: 'b1', title: 'Dế Mèn', author: '', language: 'vi', voice: 'v', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: chapters.length, createdAt: '', updatedAt: '1', undoSplit: false, contributors: [], credits: '', chapters, ...extra,
});
const paragraphs = (...texts: string[]) => texts.map((text) => ({ kind: 'text', sentences: [{ id: text, text }] }));
const content = (id: string, title: string, extra = {}) => ({ id, title, excluded: false, paragraphs: paragraphs('Dế Mèn.', 'Tác giả: Mẫu.'), ...extra });
const tts = { reachable: true, ffmpeg: true, voices: [{ id: 'v', name: 'v', displayName: 'Tiểu Áo', gender: 'male', description: '', languages: ['vi'] }] };
const idle = { job: null, chapters: [] };
const one = stat('c1', 'Chương 1');

function page(chapters: unknown[], path = '/books/b1', routes: Record<string, unknown> = {}) {
  const f = routeFetch({
    '/api/studio/tts?lang=vi': tts,
    '/api/studio/books/b1/narration': idle,
    '/api/studio/books/b1': detail(chapters),
    'POST /api/studio/books/b1/scan': { chapters: [], first: { id: '', heading: '' } },
    '/api/studio/books/b1/chapters/c0': content('c0', 'Giới thiệu', { kind: 'introduction' }),
    '/api/studio/books/b1/chapters/c1': content('c1', 'Chương 1'),
    ...routes,
  });
  renderStudio(path);
  return f;
}
const calls = (f: ReturnType<typeof routeFetch>, method: string) => f.mock.calls.filter(([, i]) => i?.method === method).map(([u, i]) => `${String(u)} ${i?.body ?? ''}`.trim());

describe('the Introduction', () => {
  it('is marked in the list, says it follows the details, and cannot be split or merged', async () => {
    page([intro, one], '/books/b1/chapters/c0');
    expect((await screen.findAllByText('Introduction')).length).toBeGreaterThan(0);
    expect(await screen.findByText(/Studio writes this Introduction/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: /split/i })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Use Book details' })).toBeNull();
    const menu = await openMenu('Chapter actions');
    expect(menu.queryByRole('menuitem', { name: /Merge/ })).toBeNull();
    expect(menu.getByRole('menuitem', { name: /Delete Chapter/ })).toBeTruthy();
  });

  it('asks before Use Book details replaces hand-written text', async () => {
    const f = page([intro, one], '/books/b1/chapters/c0', {
      '/api/studio/books/b1/chapters/c0': content('c0', 'Lời riêng', { kind: 'introduction', edited: true }),
      'POST /api/studio/books/b1/introduction': { id: 'c0' },
    });
    await userEvent.click(await screen.findByRole('button', { name: 'Use Book details' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Cancel' }));
    expect(calls(f, 'POST').filter((c) => c.includes('introduction'))).toEqual([]);
    await userEvent.click(screen.getByRole('button', { name: 'Use Book details' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Replace' }));
    await waitFor(() => expect(calls(f, 'POST')).toContain('/api/studio/books/b1/introduction {"voiceName":"Tiểu Áo"}'));
    expect(document.activeElement).toBe(screen.getByTestId('chapter-text'));
  });

  it('opens the new one, although the Chapter list does not know it yet', async () => {
    let added = false;
    page([], '/books/b1', {
      // The Book loads again more slowly than the page changes, as in a browser.
      '/api/studio/books/b1': async () => {
        if (added) await new Promise((r) => setTimeout(r, 50));
        return detail(added ? [intro, one] : [one]);
      },
      'POST /api/studio/books/b1/introduction': () => {
        added = true;
        return { id: 'c0' };
      },
    });
    await screen.findByRole('button', { name: /^Narrator voice/ });
    await choose('Book actions', 'Add Introduction');
    expect(await screen.findByText(/Studio writes this Introduction/)).toBeTruthy();
    expect((await screen.findByRole('tab', { name: /Giới thiệu/ })).getAttribute('aria-selected')).toBe('true');
  });

  it('is added from the Book menu only when there is none', async () => {
    const f = page([one], '/books/b1', { 'POST /api/studio/books/b1/introduction': { id: 'c0' } });
    await screen.findByRole('button', { name: /^Narrator voice/ });
    await choose('Book actions', 'Add Introduction');
    await waitFor(() => expect(calls(f, 'POST')).toContain('/api/studio/books/b1/introduction {"voiceName":"Tiểu Áo"}'));
    cleanup();
    page([intro, one]);
    expect((await openMenu('Book actions')).queryByRole('menuitem', { name: 'Add Introduction' })).toBeNull();
  });

  it('says a deleted Chapter is gone instead of a raw error', async () => {
    page([one], '/books/b1/chapters/c9');
    expect((await screen.findByRole('alert')).textContent).toBe('This chapter no longer exists.');
  });
});

describe('Delete Chapter', () => {
  const two = [one, stat('c2', 'Chương 2')];

  it('names the Chapter, offers Leave out instead and deletes only when confirmed', async () => {
    const f = page(two, '/books/b1/chapters/c1', { 'DELETE /api/studio/books/b1/chapters/c1': 204, 'PATCH /api/studio/books/b1/chapters': 204 });
    await choose('Chapter actions', 'Delete Chapter');
    const dialog = within(screen.getByRole('alertdialog', { name: 'Delete “Chương 1”?' }));
    expect(dialog.getByText(/cannot be undone/)).toBeTruthy();
    await userEvent.click(dialog.getByRole('button', { name: 'Cancel' }));
    expect(calls(f, 'DELETE')).toEqual([]);
    await choose('Chapter actions', 'Delete Chapter');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Leave out instead' }));
    await waitFor(() => expect(calls(f, 'PATCH')).toEqual(['/api/studio/books/b1/chapters {"ids":["c1"],"choice":"leaveOut"}']));
    await choose('Chapter actions', 'Delete Chapter');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Delete Chapter' }));
    await waitFor(() => expect(calls(f, 'DELETE')).toEqual(['/api/studio/books/b1/chapters/c1']));
  });

  it('is refused for the only Chapter', async () => {
    page([one], '/books/b1/chapters/c1');
    const item = (await openMenu('Chapter actions')).getByRole('menuitem', { name: /Delete Chapter/ });
    expect(item.getAttribute('aria-disabled') ?? String((item as HTMLButtonElement).disabled)).toBe('true');
    expect(item.textContent).toContain('A book needs at least one chapter');
  });
});

describe('the last Chapter of the text', () => {
  it('cannot be deleted when only the Introduction would remain', async () => {
    page([intro, one], '/books/b1/chapters/c1');
    const item = (await openMenu('Chapter actions')).getByRole('menuitem', { name: /Delete Chapter/ });
    expect(item.textContent).toContain('A book needs at least one chapter');
  });

  it('leaves the Introduction itself deletable', async () => {
    page([intro, one], '/books/b1/chapters/c0');
    const item = (await openMenu('Chapter actions')).getByRole('menuitem', { name: /Delete Chapter/ });
    expect(item.textContent).not.toContain('A book needs at least one chapter');
  });
});

describe('front pages in the review', () => {
  const scan = {
    chapters: [], first: { id: '', heading: '' },
    front: {
      pages: [{ id: 'c1', kind: 'information', snippet: 'Tác giả: Mẫu', ads: ['<a href="x">Zalo</a> 0900 000 000'] }],
      details: [{ chapter: 'c1', field: 'translator', value: 'Lê Thử' }],
    },
  };
  const two = [stat('c1', 'Thông tin'), stat('c2', 'Chương 1')];
  const writes = (f: ReturnType<typeof routeFetch>) => f.mock.calls.filter(([, i]) => i?.method === 'PATCH' || i?.method === 'PUT').length;

  it('is offered, changes nothing until Apply, and then saves details and leaves out pages', async () => {
    const f = page(two, '/books/b1', { 'POST /api/studio/books/b1/scan': scan, 'PUT /api/studio/books/b1': detail(two), 'PATCH /api/studio/books/b1/chapters': 204 });
    expect(await screen.findByText(/Front page found\./)).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Review' }));
    const section = within(screen.getByRole('region', { name: 'Front pages' }));
    // Advertising is shown as text, with nothing to tick or click.
    expect(section.getByText('<a href="x">Zalo</a> 0900 000 000')).toBeTruthy();
    expect(section.getAllByRole('checkbox')).toHaveLength(2);
    expect(section.queryByRole('link')).toBeNull();
    const apply = section.getByRole('button', { name: 'Apply' });
    for (const box of section.getAllByRole('checkbox')) await userEvent.click(box);
    expect(apply.getAttribute('aria-disabled')).toBe('true');
    await userEvent.click(apply);
    expect(writes(f)).toBe(0);
    for (const box of section.getAllByRole('checkbox')) await userEvent.click(box);
    await userEvent.click(apply);
    await waitFor(() => expect(calls(f, 'PATCH')).toEqual(['/api/studio/books/b1/chapters {"ids":["c1"],"choice":"leaveOut","openingPages":true}']));
    expect(calls(f, 'PUT')[0]).toContain('"contributors":[{"name":"Lê Thử","role":"trl"}]');
    // Applied, the section folds away: nothing hidden can be applied, and the focus stays on its heading.
    const region = screen.queryByRole('region', { name: 'Front pages' });
    if (region) {
      const toggle = within(region).getByRole('button', { name: 'Front pages' });
      expect(toggle.getAttribute('aria-expanded')).toBe('false');
      expect(document.activeElement).toBe(toggle);
      expect(within(region).queryByRole('button', { name: 'Apply' })).toBeNull();
      expect(within(region).queryAllByRole('checkbox')).toHaveLength(0);
      await userEvent.keyboard('{Enter}');
      expect(within(region).getAllByRole('checkbox').length).toBeGreaterThan(0);
    } else throw new Error('the front pages are gone');
  });

  it('excludes nothing when the details are refused', async () => {
    const f = page(two, '/books/b1', { 'POST /api/studio/books/b1/scan': scan, 'PUT /api/studio/books/b1': () => new Response(JSON.stringify({ error: 'too long' }), { status: 400 }) });
    await userEvent.click(await screen.findByRole('button', { name: 'Review' }));
    await userEvent.click(within(screen.getByRole('region', { name: 'Front pages' })).getByRole('button', { name: 'Apply' }));
    expect((await screen.findByRole('alert')).textContent).toBe('too long');
    expect(calls(f, 'PATCH')).toEqual([]);
  });
});

describe('after deleting the open Chapter', () => {
  it('puts the focus on the Chapter list, not on the page', async () => {
    let gone = false;
    page([], '/books/b1/chapters/c1', {
      '/api/studio/books/b1': () => detail(gone ? [stat('c2', 'Chương 2')] : [one, stat('c2', 'Chương 2')]),
      'DELETE /api/studio/books/b1/chapters/c1': () => {
        gone = true;
        return 204;
      },
    });
    await choose('Chapter actions', 'Delete Chapter');
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Delete Chapter' }));
    await waitFor(() => expect(document.activeElement).toBe(screen.getByTestId('chapter-scroller')));
  });
});
