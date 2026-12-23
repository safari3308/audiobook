import { describe, expect, it } from 'vitest';
import { screen } from '@testing-library/react';
import { entry } from '../test/fakeEventSource';
import { renderWithProviders } from '../test/helpers';
import { NarratingNow, narratingNow } from './NarratingNow';

const passage = (seq: number, extra = {}) => entry({ seq, kind: 'chunk-started', chapterTitle: 'Chương 1', chunk: 2, chunks: 3, text: 'Hai.', ...extra });

describe('narratingNow', () => {
  it('is the newest started passage, with entries of other sources in between', () => {
    const events = [passage(1), entry({ seq: 2, kind: 'tts-retry', source: 'tts' }), entry({ seq: 3, kind: 'split', source: 'text' })];
    expect(narratingNow(events)?.seq).toBe(1);
  });

  it('is nothing between two passages, after the job ends and before it starts', () => {
    expect(narratingNow([passage(1), entry({ seq: 2, kind: 'chunk-done' })])).toBeUndefined();
    expect(narratingNow([passage(1), entry({ seq: 2, kind: 'job-ended' })])).toBeUndefined();
    expect(narratingNow([passage(1), entry({ seq: 2, kind: 'job-started' })])).toBeUndefined();
    expect(narratingNow([])).toBeUndefined();
  });
});

describe('NarratingNow', () => {
  it('shows the passage and one passage that waits, clamped so it never widens the panel', () => {
    const long = 'Rất dài '.repeat(60);
    renderWithProviders(<NarratingNow events={[passage(1, { text: long, upcoming: ['Ba.', 'Bốn.'] })]} />);
    expect(screen.getByText(/Narrating now/)).toBeTruthy();
    expect(screen.getByRole('list', { name: 'Up next' }).querySelectorAll('li')).toHaveLength(1);
    expect(screen.queryByText('Bốn.')).toBeNull();
    expect(screen.getByText(long.trim()).className).toContain('line-clamp-2');
    expect(screen.getByRole('list', { name: 'Up next' }).className).toContain('grid-cols-[minmax(0,1fr)]');
  });

  it('shows nothing without a passage', () => {
    const { container } = renderWithProviders(<NarratingNow events={[]} />);
    expect(container.textContent).toBe('');
  });
});
