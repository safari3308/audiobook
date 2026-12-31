import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { MarkdownPreview } from '../api/books';
import { activateLocale } from '../i18n';
import { renderWithProviders } from '../test/helpers';
import { ReplaceMarkdownDialog } from './ReplaceMarkdownDialog';

const basePreview: MarkdownPreview = {
  version: 'v1',
  summary: {
    unchanged: 1,
    modified: 1,
    added: 1,
    removed: 1,
    beforeParagraphs: 3,
    afterParagraphs: 3,
    beforeChars: 100,
    afterChars: 80,
    changed: true,
  },
  warnings: {
    paragraphCountChanged: true,
    largeShrink: true,
    audioOutdated: true,
  },
  diff: [
    { kind: 'unchanged', before: 'Same paragraph.', after: 'Same paragraph.', beforeIndex: 0, afterIndex: 0, beforeKind: 'text', afterKind: 'text' },
    { kind: 'modified', before: 'Một câu truyên.', after: 'Một câu truyện.', beforeIndex: 1, afterIndex: 1, beforeKind: 'text', afterKind: 'quote' },
    { kind: 'removed', before: 'Gone paragraph.', beforeIndex: 2, beforeKind: 'text' },
    { kind: 'added', after: 'New paragraph.', afterIndex: 2, afterKind: 'heading' },
  ],
};

function renderDialog(overrides: Partial<Parameters<typeof ReplaceMarkdownDialog>[0]> = {}) {
  const props: Parameters<typeof ReplaceMarkdownDialog>[0] = {
    chapterTitle: 'Chapter 1',
    markdown: 'Some markdown',
    onMarkdownChange: vi.fn(),
    preview: basePreview,
    previewedMarkdown: 'Some markdown',
    previewing: false,
    onPreview: vi.fn(),
    showUnchanged: false,
    onShowUnchangedChange: vi.fn(),
    applying: false,
    error: '',
    sessionExpired: false,
    conflict: null,
    onResolveConflict: vi.fn(),
    onApply: vi.fn(),
    onClose: vi.fn(),
    ...overrides,
  };
  renderWithProviders(<ReplaceMarkdownDialog {...props} />);
  return props;
}

beforeEach(() => activateLocale('en'));

describe('ReplaceMarkdownDialog', () => {
  it('renders summary counts, warnings, inline diff highlights, and toggles unchanged rows', async () => {
    const props = renderDialog();
    expect(screen.getByRole('dialog')).toBeTruthy();
    const summary = screen.getByTestId('markdown-summary');
    expect(summary.textContent).toContain('1 unchanged');
    expect(summary.textContent).toContain('1 modified');
    expect(summary.textContent).toContain('1 added');
    expect(summary.textContent).toContain('1 removed');
    expect(summary.textContent).toContain('-20 (-20%)');

    const warnings = screen.getByTestId('markdown-warnings');
    expect(warnings.textContent).toContain('Paragraph count changed');
    expect(warnings.textContent).toContain('Text shrank by more than 15%');
    expect(warnings.textContent).toContain('outdated');

    const list = screen.getByTestId('markdown-diff-list');
    expect(within(list).queryByText('Same paragraph.')).toBeNull();
    expect(list.querySelector('[data-diff="removed"]')?.textContent).toBe('ê');
    expect(list.querySelector('[data-diff="added"]')?.textContent).toBe('ệ');

    await userEvent.click(screen.getByRole('checkbox', { name: 'Show unchanged' }));
    expect(props.onShowUnchangedChange).toHaveBeenCalledWith(true);

    await userEvent.click(screen.getByRole('button', { name: 'Apply changes' }));
    expect(props.onApply).toHaveBeenCalledOnce();
  });

  it('shows unchanged rows when showUnchanged is true', () => {
    renderDialog({ showUnchanged: true });
    expect(within(screen.getByTestId('markdown-diff-list')).getByText('Same paragraph.')).toBeTruthy();
  });

  it('disables Apply when input is empty, unchanged, or edited since preview', () => {
    renderDialog({ markdown: '   ', preview: null, previewedMarkdown: '' });
    expect((screen.getByRole('button', { name: 'Apply changes' }) as HTMLButtonElement).disabled).toBe(true);

    renderDialog({ markdown: 'Edited after preview', previewedMarkdown: 'Old previewed text' });
    const editedApply = screen.getAllByRole('button', { name: 'Apply changes' }).at(-1) as HTMLButtonElement;
    expect(editedApply.disabled).toBe(true);

    renderDialog({
      preview: {
        ...basePreview,
        summary: { ...basePreview.summary, modified: 0, added: 0, removed: 0, changed: false },
        warnings: { paragraphCountChanged: false, largeShrink: false, audioOutdated: false },
        diff: [basePreview.diff[0]],
      },
    });
    expect(screen.getAllByText(/No changes found/).length).toBeGreaterThan(0);
    const applyButtons = screen.getAllByRole('button', { name: 'Apply changes' }) as HTMLButtonElement[];
    expect(applyButtons.every((b) => b.disabled)).toBe(true);
  });

  it('shows conflict recovery and session-expired link without hiding pasted text', async () => {
    const props = renderDialog({
      conflict: { message: 'chapter changed elsewhere' },
      sessionExpired: true,
      error: 'sign in required',
    });
    const conflict = screen.getByTestId('markdown-conflict');
    expect(conflict.textContent).toContain('chapter changed elsewhere');
    expect(conflict.textContent).toContain('Your pasted Markdown is still here.');
    expect(screen.getByText(/Your session ended/)).toBeTruthy();
    const signInLink = screen.getByRole('link', { name: 'Sign in again' });
    expect(signInLink.getAttribute('href')).toBe('/auth/login');
    expect(signInLink.getAttribute('target')).toBe('_blank');
    expect((screen.getByRole('button', { name: 'Apply changes' }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole('textbox', { name: 'Pasted Markdown' }) as HTMLTextAreaElement).value).toBe('Some markdown');

    await userEvent.click(screen.getByRole('button', { name: 'Preview against latest' }));
    expect(props.onResolveConflict).toHaveBeenCalledOnce();
  });

  it('closes on Escape when not applying', async () => {
    const props = renderDialog();
    await userEvent.keyboard('{Escape}');
    expect(props.onClose).toHaveBeenCalledOnce();
  });
});
