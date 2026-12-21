import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders } from '../test/helpers';
import type { Problem } from '../lib/problems';
import { MAX_PROBLEM_ROWS, ProblemsList } from './ProblemsList';

beforeEach(() => activateLocale('en'));

const p = (o: Partial<Problem> & Pick<Problem, 'kind' | 'chapterId'>): Problem => ({ id: `${o.kind}:${o.chapterId}`, chapterTitle: `Title ${o.chapterId}`, ...o });

describe('ProblemsList', () => {
  it('says so when there are no problems', () => {
    renderWithProviders(<ProblemsList problems={[]} onOpen={() => {}} />);
    expect(screen.getByRole('status').textContent).toBe('No problems found.');
  });

  it('describes each kind and opens the Chapter with one click', async () => {
    const onOpen = vi.fn();
    renderWithProviders(
      <ProblemsList
        onOpen={onOpen}
        problems={[
          p({ kind: 'failed', chapterId: 'a', error: 'engine exploded' }),
          p({ kind: 'failed', chapterId: 'b' }),
          p({ kind: 'stale', chapterId: 'c' }),
          p({ kind: 'gap', chapterId: 'd', missing: { from: 5, to: 7 } }),
          p({ kind: 'gap', chapterId: 'e', repeat: 3 }),
        ]}
      />
    );
    expect(screen.getByText('Narration failed: engine exploded')).toBeTruthy();
    expect(screen.getByText('Narration failed')).toBeTruthy();
    expect(screen.getByText('Audio is outdated, narrate again')).toBeTruthy();
    expect(screen.getByText('Chapters 5 to 7 are missing before this one')).toBeTruthy();
    expect(screen.getByText('Chapter number 3 repeats or goes back')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: /Title c/ }));
    expect(onOpen).toHaveBeenCalledWith('c');
  });

  it('keeps rows distinct when two Chapters share a title', () => {
    const same = [p({ kind: 'stale', chapterId: 'a', chapterTitle: 'Same' }), p({ kind: 'stale', chapterId: 'b', chapterTitle: 'Same' })];
    renderWithProviders(<ProblemsList problems={same} onOpen={() => {}} />);
    expect(screen.getAllByRole('button')).toHaveLength(2);
  });

  it('draws at most 200 rows and says how many there are', () => {
    const many = Array.from({ length: MAX_PROBLEM_ROWS + 25 }, (_, i) => p({ kind: 'stale', chapterId: `c${i}` }));
    renderWithProviders(<ProblemsList problems={many} onOpen={() => {}} />);
    expect(screen.getAllByRole('button')).toHaveLength(MAX_PROBLEM_ROWS);
    expect(screen.getByText('Showing the first 200 of 225 problems.')).toBeTruthy();
  });
});
