import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { routeFetch } from '../test/helpers';
import { choose, openMenu, renderStudio } from '../test/studio';

beforeEach(() => {
  activateLocale('en');
  localStorage.clear();
});
afterEach(() => vi.unstubAllGlobals());

const chapter = (id: string, title: string) => ({ id, title, excluded: false, paragraphCount: 9, characterCount: 1000 });
const detail = (extra = {}) => ({
  id: 'b1', title: 'Dế Mèn', author: '', language: 'vi', voice: 'v', speed: 1, sourceFormat: 'txt', sourceFileName: 'a.txt',
  hasCover: false, chapterCount: 3, createdAt: '', updatedAt: '1', undoSplit: false,
  chapters: [chapter('c1', 'Chương 1: Đầu'), chapter('c2', 'Chương 4: Bốn'), chapter('c3', 'Chương 5: Năm')],
  ...extra,
});
const tts = { reachable: true, ffmpeg: true, voices: [{ id: 'v', name: 'v', gender: 'male', description: '', languages: ['vi'] }] };
const idle = { job: null, chapters: [] };
const running = { job: { state: 'running', bookId: 'b1', chapterId: 'c1' }, chapters: [] };
const scanBody = { chapters: [{ id: 'c1', matches: [{ paragraph: 2, number: 2, text: 'Chương 2' }, { paragraph: 5, number: 3, text: 'Chương 3' }] }] };

async function app(routes: Record<string, unknown>) {
  const f = routeFetch({ '/api/studio/tts?lang=vi': tts, '/api/studio/books/b1/narration': idle, '/api/studio/books/b1': detail(), ...routes });
  renderStudio('/books/b1');
  await choose('Book actions', 'Chapter numbers');
  return f;
}

describe('chapter numbers review', () => {
  it('opens on the gaps with what is missing on the row, and can show every chapter again', async () => {
    await app({});
    expect(await screen.findByText('Gaps found: 1')).toBeTruthy();
    expect(screen.getByText('Missing 2–3')).toBeTruthy();
    expect(screen.queryByRole('link', { name: 'Chương 5: Năm' })).toBeNull(); // not next to a jump
    expect(screen.getByRole('link', { name: 'Chương 1: Đầu' })).toBeTruthy(); // before the jump
    expect(screen.getByRole('link', { name: 'Chương 4: Bốn' })).toBeTruthy(); // after it
    expect(screen.getByText(/2 of 3 chapters/).textContent).toContain('Number gaps');
    await userEvent.click(screen.getByRole('checkbox', { name: 'Show only gaps' }));
    expect(screen.getByRole('link', { name: 'Chương 5: Năm' })).toBeTruthy();
    expect(screen.queryByText('Missing 2–3')).toBeNull(); // the row shows the narration state again
  });

  it('clears the gaps filter when the Chapter numbers panel is closed, and gives focus back', async () => {
    await app({});
    await screen.findByText('Gaps found: 1');
    expect(screen.getAllByRole('listitem').filter((li) => li.querySelector('a'))).toHaveLength(2);
    await userEvent.click(screen.getByRole('button', { name: 'Close chapter numbers' }));
    expect(screen.queryByRole('checkbox', { name: 'Show only gaps' })).toBeNull();
    expect(screen.getAllByRole('listitem')).toHaveLength(3);
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Book actions' }));
  });

  it('takes the focus when it opens, again when it is chosen again, and closes with Escape', async () => {
    await app({ 'POST /api/studio/books/b1/scan': scanBody });
    const panel = () => screen.getByRole('region', { name: 'Chapter numbers' });
    expect(document.activeElement).toBe(panel());
    await userEvent.tab();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Close chapter numbers' }));
    await choose('Book actions', 'Chapter numbers');
    expect(document.activeElement).toBe(panel());

    // A dialog of the panel uses its own Escape.
    await userEvent.click(screen.getByRole('button', { name: 'Find hidden headings' }));
    await userEvent.click(await screen.findByRole('button', { name: 'Split all (2)' }));
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(panel()).toBeTruthy();

    // Its text field has no Escape of its own.
    screen.getByRole('textbox', { name: 'Chapter number pattern' }).focus();
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('region', { name: 'Chapter numbers' })).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Book actions' }));
    expect(screen.getByRole('link', { name: 'Chương 5: Năm' })).toBeTruthy();
  });

  it('reports repeats and invalid patterns, and remembers the pattern per book', async () => {
    await app({ '/api/studio/books/b1': detail({ chapters: [chapter('c1', 'Chương 3'), chapter('c2', 'Chương 3')] }) });
    expect(await screen.findByText('Repeats 3')).toBeTruthy();
    const box = screen.getByRole('textbox', { name: 'Chapter number pattern' });
    await userEvent.clear(box);
    await userEvent.type(box, '(');
    expect((await screen.findByRole('alert')).textContent).toBe('Invalid pattern');
    expect(localStorage.getItem('audiobook.numberPattern.b1')).toBe('(');
  });

  it('scans, previews, splits everything after confirming and shows the result', async () => {
    const f = await app({
      'POST /api/studio/books/b1/scan': scanBody,
      'POST /api/studio/books/b1/split-bulk': { created: 2, skipped: 0 },
    });
    await userEvent.click(await screen.findByRole('button', { name: 'Find hidden headings' }));
    expect(await screen.findByText('1 chapter contains headings. Splitting creates 2 new chapters.')).toBeTruthy();
    expect(screen.getByText(/Chương 1: Đầu → 1–3 \(3\) ✓/)).toBeTruthy();
    expect((await openMenu('Actions for Chương 1: Đầu')).getByRole('menuitem', { name: 'Split at headings (2)' })).toBeTruthy();
    await userEvent.keyboard('{Escape}');
    await userEvent.click(screen.getByRole('button', { name: 'Split all (2)' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Split' }));
    expect(await screen.findByText('Created 2 chapters.')).toBeTruthy();
    const call = f.mock.calls.find(([u]) => String(u).endsWith('/split-bulk'));
    expect(JSON.parse(String(call?.[1]?.body))).toEqual({ cuts: [{ chapter: 'c1', paragraphs: [2, 5] }] });
    expect(screen.queryByRole('button', { name: /Split all/ })).toBeNull(); // the scan is stale now
  });

  it('splits one chapter from its row, and warns about problems and audio', async () => {
    const f = await app({
      '/api/studio/books/b1/narration': { job: null, chapters: [{ id: 'c1', state: 'ready', parts: 1, durationSeconds: 5 }] },
      'POST /api/studio/books/b1/scan': { chapters: [{ id: 'c1', matches: [{ paragraph: 2, number: 2, text: 'Chương 2' }] }] },
      'POST /api/studio/books/b1/chapters/c1/split-many': { created: [{ id: 'n1', title: 'x' }], skipped: 1 },
    });
    await userEvent.click(await screen.findByRole('button', { name: 'Find hidden headings' }));
    expect(await screen.findByText(/still missing numbers/)).toBeTruthy();
    expect(screen.getByText(/1 chapter would still have numbering problems/)).toBeTruthy();
    expect(screen.getByText(/1 of these chapters has audio/)).toBeTruthy();
    await choose('Actions for Chương 1: Đầu', 'Split at headings (1)');
    expect(await screen.findByText('Created 1 chapter, skipped 1.')).toBeTruthy();
    const call = f.mock.calls.find(([u]) => String(u).endsWith('/chapters/c1/split-many'));
    expect(JSON.parse(String(call?.[1]?.body))).toEqual({ paragraphs: [2] });
    expect(f.mock.calls.some(([u]) => String(u).endsWith('/split-bulk'))).toBe(false); // keeps the bulk snapshot
  });

  it('says when no headings were found', async () => {
    await app({ 'POST /api/studio/books/b1/scan': { chapters: [] } });
    await userEvent.click(await screen.findByRole('button', { name: 'Find hidden headings' }));
    expect(await screen.findByText('No headings found inside the chapters before a gap.')).toBeTruthy();
  });

  it('shows a server error from the scan', async () => {
    await app({ 'POST /api/studio/books/b1/scan': () => new Response(JSON.stringify({ error: 'pattern is not valid' }), { status: 400 }) });
    await userEvent.click(await screen.findByRole('button', { name: 'Find hidden headings' }));
    expect((await screen.findByRole('alert')).textContent).toBe('pattern is not valid');
  });

  it('undoes the last bulk split after confirming', async () => {
    let undoSplit = true;
    const f = await app({
      '/api/studio/books/b1': () => detail({ undoSplit }),
      'POST /api/studio/books/b1/split-bulk/undo': () => {
        undoSplit = false;
        return { restored: 1, skipped: 0 };
      },
    });
    await userEvent.click(await screen.findByRole('button', { name: 'Undo last bulk split' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Undo' }));
    expect(await screen.findByText('Restored the chapters from before the last bulk split.')).toBeTruthy();
    expect(f.mock.calls.some(([u, i]) => String(u).endsWith('/split-bulk/undo') && i?.method === 'POST')).toBe(true);
    // The button is gone with the undo; the focus stays in the panel.
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('region', { name: 'Chapter numbers' })));
  });

  it('reports chapters the undo had to leave alone', async () => {
    await app({ '/api/studio/books/b1': detail({ undoSplit: true }), 'POST /api/studio/books/b1/split-bulk/undo': { restored: 2, skipped: 1 } });
    await userEvent.click(await screen.findByRole('button', { name: 'Undo last bulk split' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Undo' }));
    expect(await screen.findByText('Restored 2 chapters; 1 had changed since and were left alone.')).toBeTruthy();
  });

  it('drops a scan once the chapters change', async () => {
    let book = detail();
    await app({ '/api/studio/books/b1': () => book, 'POST /api/studio/books/b1/scan': scanBody, 'PATCH /api/studio/books/b1/chapters': 204 });
    await userEvent.click(await screen.findByRole('button', { name: 'Find hidden headings' }));
    expect(await screen.findByRole('button', { name: 'Split all (2)' })).toBeTruthy();
    book = detail({ chapters: [chapter('c1', 'Chương 1: Đầu'), { ...chapter('c2', 'Chương 4: Bốn'), paragraphCount: 10 }, chapter('c3', 'Chương 5: Năm')] });
    await choose('Actions for Chương 4: Bốn', 'Exclude');
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Split all (2)' })).toBeNull());
  });

  it('waits while narration runs', async () => {
    await app({ '/api/studio/books/b1/narration': running, '/api/studio/books/b1': detail({ undoSplit: true }) });
    expect(await screen.findByText(/Narration is running; splitting chapters waits/)).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Find hidden headings' }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole('button', { name: 'Undo last bulk split' }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('cancels a confirmation', async () => {
    await app({ 'POST /api/studio/books/b1/scan': scanBody, '/api/studio/books/b1': detail({ undoSplit: true }) });
    await userEvent.click(await screen.findByRole('button', { name: 'Undo last bulk split' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('alertdialog')).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: 'Find hidden headings' }));
    await userEvent.click(await screen.findByRole('button', { name: 'Split all (2)' }));
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('alertdialog')).toBeNull();
  });

  it('lists at most 40 chapters in the preview (the last chapter has no jump after it)', async () => {
    const many = Array.from({ length: 45 }, (_, i) => chapter(`k${i}`, `Chương ${i * 3 + 1}`));
    await app({
      '/api/studio/books/b1': detail({ chapters: many }),
      'POST /api/studio/books/b1/scan': {
        chapters: many.map((c, i) => ({ id: c.id, matches: [{ paragraph: 1, number: i * 3 + 2, text: '' }, { paragraph: 2, number: i * 3 + 3, text: '' }] })),
      },
    });
    await userEvent.click(await screen.findByRole('button', { name: 'Find hidden headings' }));
    await waitFor(() => expect(screen.getByText(/and 4 more/)).toBeTruthy());
  });
});
