import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { SpellIssue } from '../api/spellcheck';
import { activateLocale } from '../i18n';
import { renderWithProviders } from '../test/helpers';
import { SpellIssuePopover } from './SpellIssuePopover';

const baseIssue: SpellIssue = {
  id: 'i1',
  chapterId: 'c1',
  paragraphIndex: 0,
  start: 0,
  end: 5,
  original: 'sử lý',
  suggestions: ['xử lý'],
  reason: 'Common confusion pair',
  source: 'offline',
  kind: 'confusion',
};

beforeEach(() => {
  activateLocale('en');
});

describe('SpellIssuePopover', () => {
  it('renders suggestions, reason, and triggers accept, ignore, book/studio dictionary, and close actions', async () => {
    const onAccept = vi.fn();
    const onIgnore = vi.fn();
    const onAddBookWord = vi.fn();
    const onAddStudioWord = vi.fn();
    const onClose = vi.fn();

    renderWithProviders(
      <SpellIssuePopover
        issue={baseIssue}
        anchorRect={{ left: 100, top: 100, bottom: 120 }}
        onAccept={onAccept}
        onIgnore={onIgnore}
        onAddBookWord={onAddBookWord}
        onAddStudioWord={onAddStudioWord}
        onClose={onClose}
      />
    );

    expect(screen.getByText('sử lý')).toBeTruthy();
    expect(screen.getByText('Spelling')).toBeTruthy();
    expect(screen.getByText('Common confusion pair')).toBeTruthy();

    await userEvent.click(screen.getByRole('button', { name: 'xử lý' }));
    expect(onAccept).toHaveBeenCalledWith(baseIssue, 'xử lý');

    await userEvent.click(screen.getByRole('button', { name: 'Ignore' }));
    expect(onIgnore).toHaveBeenCalledWith(baseIssue);

    await userEvent.click(screen.getByRole('button', { name: 'Add to Book dictionary' }));
    expect(onAddBookWord).toHaveBeenCalledWith('sử lý');

    await userEvent.click(screen.getByRole('button', { name: 'Add to Studio dictionary' }));
    expect(onAddStudioWord).toHaveBeenCalledWith('sử lý');

    await userEvent.click(screen.getByRole('button', { name: 'Close suggestions' }));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('shows Context badge and empty suggestions message for LLM issue without candidates, calls onDismiss, and closes on Escape', async () => {
    const onClose = vi.fn();
    const onDismiss = vi.fn();
    const onIgnore = vi.fn();
    const llmIssue: SpellIssue = { ...baseIssue, source: 'llm', suggestions: [], reason: 'Check context' };
    renderWithProviders(
      <SpellIssuePopover
        issue={llmIssue}
        anchorRect={{ left: 990, top: 720, bottom: 740 }}
        onAccept={vi.fn()}
        onIgnore={onIgnore}
        onDismiss={onDismiss}
        onAddBookWord={vi.fn()}
        onAddStudioWord={vi.fn()}
        onClose={onClose}
      />
    );

    expect(screen.getByText('Context')).toBeTruthy();
    expect(screen.getByText('No suggestions available.')).toBeTruthy();

    await userEvent.click(screen.getByRole('button', { name: 'Dismiss' }));
    expect(onDismiss).toHaveBeenCalledWith(llmIssue);
    expect(onIgnore).not.toHaveBeenCalled();

    await userEvent.keyboard('{Escape}');
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('closes on outside pointerdown', async () => {
    const onClose = vi.fn();
    renderWithProviders(
      <div>
        <button type="button">Outside</button>
        <SpellIssuePopover
          issue={baseIssue}
          anchorRect={{ left: 10, top: 10, bottom: 30 }}
          onAccept={vi.fn()}
          onIgnore={vi.fn()}
          onAddBookWord={vi.fn()}
          onAddStudioWord={vi.fn()}
          onClose={onClose}
        />
      </div>
    );

    await userEvent.click(screen.getByRole('button', { name: 'Outside' }));
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
