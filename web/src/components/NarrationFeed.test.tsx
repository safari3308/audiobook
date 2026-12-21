import { describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '../test/helpers';
import type { NarrationEvent } from '../api/narration';
import { NarrationFeed, summarize } from './NarrationFeed';

const job = (state: 'running' | 'done') => ({ bookId: 'b', state, chunksDone: 1, chunksTotal: 3 });
const ev = (seq: number, kind: NarrationEvent['kind'], extra: Partial<NarrationEvent> = {}): NarrationEvent => ({
  seq, at: '2026-12-21T00:00:00Z', kind, bookId: 'b', chapterTitle: 'Chương 1', job: job('running'), ...extra,
});

describe('summarize', () => {
  it('finds the running chunk and lists finished ones newest first', () => {
    const events = [
      ev(1, 'job-started'),
      ev(2, 'chunk-started', { chunk: 1, chunks: 3, text: 'A.' }),
      ev(3, 'chunk-done', { chunk: 1, chunks: 3, text: 'A.' }),
      ev(4, 'chunk-started', { chunk: 2, chunks: 3, text: 'B.', upcoming: ['C.'] }),
    ];
    const v = summarize(events);
    expect(v.running).toBe(true);
    expect(v.now?.text).toBe('B.');
    expect(v.history.map((e) => e.text)).toEqual(['A.']);
  });

  it('has no running chunk between chunks or after the job ends', () => {
    expect(summarize([ev(1, 'chunk-started', { text: 'A.' }), ev(2, 'chunk-done', { text: 'A.' })]).now).toBeUndefined();
    const ended = [ev(1, 'chunk-started', { text: 'A.' }), ev(2, 'job-ended', { job: job('done') })];
    expect(summarize(ended).now).toBeUndefined();
    expect(summarize([]).running).toBe(false);
  });
});

describe('NarrationFeed', () => {
  it('shows an empty state with Clear disabled', () => {
    renderWithProviders(<NarrationFeed events={[]} onClear={() => {}} />);
    expect(screen.getByText('Nothing narrated yet.')).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Clear' }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('shows now, up next and recent chunks, marks failures and cache hits, and clears', async () => {
    const onClear = vi.fn();
    const events = [
      ev(1, 'chunk-done', { chunk: 1, chunks: 4, text: 'Một.', cached: true }),
      ev(2, 'chapter-failed', { error: 'boom' }),
      ev(3, 'chunk-started', { chunk: 2, chunks: 4, text: 'Hai.', upcoming: ['Ba.', 'Bốn.'] }),
    ];
    renderWithProviders(<NarrationFeed events={events} onClear={onClear} />);
    expect(screen.getByText('Hai.')).toBeTruthy();
    expect(screen.getByText(/Narrating now/)).toBeTruthy();
    expect(screen.getAllByRole('listitem').map((li) => li.textContent)).toEqual(
      expect.arrayContaining([expect.stringContaining('Ba.'), expect.stringContaining('boom'), expect.stringContaining('Một.')])
    );
    expect(screen.queryByText('Bốn.')).toBeNull(); // Up next shows one chunk
    expect(screen.getByText(/from cache/)).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Clear' }));
    expect(onClear).toHaveBeenCalled();
  });

  it('shows one chunk under up next and clamps long text to two lines instead of widening the panel', () => {
    const long = 'Rất dài '.repeat(60);
    const events = [
      ev(1, 'chunk-done', { chunk: 1, chunks: 4, text: long }),
      ev(2, 'chunk-started', { chunk: 2, chunks: 4, text: long, upcoming: ['Ba.', 'Bốn.', 'Năm.'] }),
    ];
    renderWithProviders(<NarrationFeed events={events} onClear={() => {}} />);
    expect(screen.getByRole('list', { name: 'Up next' }).querySelectorAll('li')).toHaveLength(1);
    expect(screen.queryByText('Bốn.')).toBeNull();
    const clamped = screen.getAllByText(long.trim());
    expect(clamped).toHaveLength(2);
    for (const node of clamped) expect(node.className).toMatch(/line-clamp-2.*break-words|break-words.*line-clamp-2/);
    // The clamp is on an inner element, not on the padded row, and `block` would override its -webkit-box display.
    const next = screen.getByRole('list', { name: 'Up next' }).querySelector('li')!;
    expect(next.className).not.toContain('line-clamp');
    expect(next.querySelector('span')?.className).toContain('line-clamp-2');
    for (const node of [...clamped, next.querySelector('span')!]) expect(node.className).not.toMatch(/\bblock\b/);
    // Every grid has a shrinkable column, or one long line stretches the whole panel.
    for (const grid of [screen.getByRole('region', { name: 'Narration feed' }), screen.getByRole('list', { name: 'Up next' }), screen.getByRole('list', { name: 'Recent' })]) {
      expect(grid.className).toContain('grid-cols-[minmax(0,1fr)]');
    }
  });
});
