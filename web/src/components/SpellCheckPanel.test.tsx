import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { SpellIssue } from '../api/spellcheck';
import { activateLocale } from '../i18n';
import { renderWithProviders } from '../test/helpers';
import { MAX_SPELL_ROWS, SpellCheckPanel } from './SpellCheckPanel';

const mkIssue = (over: Partial<SpellIssue> = {}): SpellIssue => ({
  id: 'i1',
  chapterId: 'c1',
  paragraphIndex: 0,
  start: 0,
  end: 3,
  original: 'teh',
  suggestions: ['the'],
  source: 'offline',
  kind: 'spelling',
  ...over,
});

beforeEach(() => {
  activateLocale('en');
});

describe('SpellCheckPanel', () => {
  it('shows initial empty state before scanning and toggles controls', async () => {
    const onScanBook = vi.fn();
    const onFilterChange = vi.fn();
    const onIncludeExcludedChange = vi.fn();
    const onAllowEnglishChange = vi.fn();

    renderWithProviders(
      <SpellCheckPanel
        language="vi"
        hasScanned={false}
        totalCount={0}
        groups={[]}
        scanning={false}
        applying={false}
        error=""
        filter="all"
        includeExcluded={false}
        allowEnglish={true}
        onScanBook={onScanBook}
        onFilterChange={onFilterChange}
        onIncludeExcludedChange={onIncludeExcludedChange}
        onAllowEnglishChange={onAllowEnglishChange}
        onJump={vi.fn()}
        onAccept={vi.fn()}
        onAcceptAllChapter={vi.fn()}
        onIgnore={vi.fn()}
        onAddBookWord={vi.fn()}
        onAddStudioWord={vi.fn()}
      />
    );

    expect(screen.getByText(/Run Spell Check Book/)).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Spell Check Book' }));
    expect(onScanBook).toHaveBeenCalledTimes(1);

    await userEvent.click(screen.getByRole('button', { name: 'Context' }));
    expect(onFilterChange).toHaveBeenCalledWith('context');

    await userEvent.click(screen.getByLabelText('Include Leave out chapters'));
    expect(onIncludeExcludedChange).toHaveBeenCalledWith(true);

    await userEvent.click(screen.getByLabelText('Allow English words'));
    expect(onAllowEnglishChange).toHaveBeenCalledWith(false);
  });

  it('renders grouped issues with quick actions and Accept all per chapter', async () => {
    const onJump = vi.fn();
    const onAccept = vi.fn();
    const onAcceptAllChapter = vi.fn();
    const onIgnore = vi.fn();
    const onAddBookWord = vi.fn();
    const onAddStudioWord = vi.fn();
    const i1 = mkIssue({ id: 'i1', original: 'sử lý', suggestions: ['xử lý'], reason: 'Confusion' });
    const i2 = mkIssue({ id: 'i2', original: 'Ngườii', suggestions: [], source: 'llm' });

    renderWithProviders(
      <SpellCheckPanel
        language="en"
        hasScanned={true}
        totalCount={2}
        groups={[{ chapterId: 'c1', title: 'Chapter One', issues: [i1, i2] }]}
        scanning={false}
        applying={false}
        error="Some warning"
        filter="all"
        includeExcluded={false}
        allowEnglish={true}
        onScanBook={vi.fn()}
        onFilterChange={vi.fn()}
        onIncludeExcludedChange={vi.fn()}
        onAllowEnglishChange={vi.fn()}
        onJump={onJump}
        onAccept={onAccept}
        onAcceptAllChapter={onAcceptAllChapter}
        onIgnore={onIgnore}
        onAddBookWord={onAddBookWord}
        onAddStudioWord={onAddStudioWord}
      />
    );

    expect(screen.queryByLabelText('Allow English words')).toBeNull();
    expect(screen.getByRole('alert').textContent).toBe('Some warning');
    expect(screen.getByRole('heading', { name: 'Chapter One' })).toBeTruthy();
    expect(screen.getByText('Confusion')).toBeTruthy();

    await userEvent.click(screen.getByRole('button', { name: /^sử lý/ }));
    expect(onJump).toHaveBeenCalledWith(i1);

    await userEvent.click(screen.getByRole('button', { name: 'Accept xử lý for sử lý' }));
    expect(onAccept).toHaveBeenCalledWith(i1);

    await userEvent.click(screen.getByRole('button', { name: 'Ignore sử lý' }));
    expect(onIgnore).toHaveBeenCalledWith(i1);

    await userEvent.click(screen.getByRole('button', { name: 'Add sử lý to Book dictionary' }));
    expect(onAddBookWord).toHaveBeenCalledWith('sử lý');

    await userEvent.click(screen.getByRole('button', { name: 'Add sử lý to Studio dictionary' }));
    expect(onAddStudioWord).toHaveBeenCalledWith('sử lý');

    await userEvent.click(screen.getByRole('button', { name: 'Accept all (1)' }));
    expect(onAcceptAllChapter).toHaveBeenCalledWith('c1', [i1, i2]);
  });

  it('caps rendered rows at MAX_SPELL_ROWS and shows truncation notice', () => {
    const many = Array.from({ length: MAX_SPELL_ROWS + 5 }, (_, idx) =>
      mkIssue({ id: `i-${idx}`, original: `w${idx}`, suggestions: [] })
    );
    renderWithProviders(
      <SpellCheckPanel
        language="vi"
        hasScanned={true}
        truncated={false}
        totalCount={many.length}
        groups={[{ chapterId: 'c1', title: 'Big Chapter', issues: many }]}
        scanning={false}
        applying={false}
        error=""
        filter="all"
        includeExcluded={false}
        allowEnglish={true}
        onScanBook={vi.fn()}
        onFilterChange={vi.fn()}
        onIncludeExcludedChange={vi.fn()}
        onAllowEnglishChange={vi.fn()}
        onJump={vi.fn()}
        onAccept={vi.fn()}
        onAcceptAllChapter={vi.fn()}
        onIgnore={vi.fn()}
        onAddBookWord={vi.fn()}
        onAddStudioWord={vi.fn()}
      />
    );

    expect(screen.getByText(`Showing the first ${MAX_SPELL_ROWS} of ${many.length} issues.`)).toBeTruthy();
  });

  it('shows clean empty message after a scan with zero issues and spinner when scanning', () => {
    renderWithProviders(
      <SpellCheckPanel
        language="en"
        hasScanned={true}
        totalCount={0}
        groups={[]}
        scanning={true}
        applying={false}
        error=""
        filter="all"
        includeExcluded={false}
        allowEnglish={true}
        onScanBook={vi.fn()}
        onFilterChange={vi.fn()}
        onIncludeExcludedChange={vi.fn()}
        onAllowEnglishChange={vi.fn()}
        onJump={vi.fn()}
        onAccept={vi.fn()}
        onAcceptAllChapter={vi.fn()}
        onIgnore={vi.fn()}
        onAddBookWord={vi.fn()}
        onAddStudioWord={vi.fn()}
      />
    );
    expect(screen.getByText('No spelling issues found.')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Checking…' })).toBeTruthy();
  });

  it('disables row Accept button while applying is true', () => {
    const i1 = mkIssue({ id: 'i1', original: 'teh', suggestions: ['the'] });
    renderWithProviders(
      <SpellCheckPanel
        language="en"
        hasScanned={true}
        totalCount={1}
        groups={[{ chapterId: 'c1', title: 'Chapter One', issues: [i1] }]}
        scanning={false}
        applying={true}
        error=""
        filter="all"
        includeExcluded={false}
        allowEnglish={true}
        onScanBook={vi.fn()}
        onFilterChange={vi.fn()}
        onIncludeExcludedChange={vi.fn()}
        onAllowEnglishChange={vi.fn()}
        onJump={vi.fn()}
        onAccept={vi.fn()}
        onAcceptAllChapter={vi.fn()}
        onIgnore={vi.fn()}
        onAddBookWord={vi.fn()}
        onAddStudioWord={vi.fn()}
      />
    );
    expect((screen.getByRole('button', { name: 'Accept the for teh' }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole('button', { name: 'Accept all (1)' }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('renders Context Proofread controls, Force re-check, progress bar, unconfigured hint, error, and Dismiss on LLM rows', async () => {
    const onStart = vi.fn();
    const onCancel = vi.fn();
    const onForceChange = vi.fn();
    const onDismiss = vi.fn();
    const llm = mkIssue({ id: 'p1:0', source: 'llm', original: 'sử lý', suggestions: ['xử lý'], reason: 'Wrong verb' });

    const { unmount } = renderWithProviders(
      <SpellCheckPanel
        language="vi"
        hasScanned={true}
        totalCount={1}
        groups={[{ chapterId: 'c1', title: 'Chapter One', issues: [llm] }]}
        scanning={false}
        applying={false}
        error=""
        filter="context"
        includeExcluded={false}
        allowEnglish={true}
        onScanBook={vi.fn()}
        onFilterChange={vi.fn()}
        onIncludeExcludedChange={vi.fn()}
        onAllowEnglishChange={vi.fn()}
        onJump={vi.fn()}
        onAccept={vi.fn()}
        onAcceptAllChapter={vi.fn()}
        onIgnore={vi.fn()}
        onAddBookWord={vi.fn()}
        onAddStudioWord={vi.fn()}
        proofread={{
          hasChapter: true,
          configured: false,
          model: '',
          running: false,
          force: false,
          batch: null,
          error: 'Endpoint failed',
          unconfiguredHint: true,
          onForceChange,
          onStart,
          onCancel,
          onDismiss,
        }}
      />
    );

    await userEvent.click(screen.getByRole('button', { name: 'Context Proofread' }));
    expect(onStart).toHaveBeenCalledTimes(1);

    await userEvent.click(screen.getByLabelText('Force re-check'));
    expect(onForceChange).toHaveBeenCalledWith(true);

    expect(screen.getByRole('link', { name: 'Studio Settings' }).getAttribute('href')).toBe('/?settings=llm');
    expect(screen.getByRole('alert').textContent).toBe('Endpoint failed');

    await userEvent.click(screen.getByRole('button', { name: 'Dismiss sử lý' }));
    expect(onDismiss).toHaveBeenCalledWith(llm);

    unmount();
    renderWithProviders(
      <SpellCheckPanel
        language="vi"
        hasScanned={true}
        totalCount={0}
        groups={[]}
        scanning={false}
        applying={false}
        error=""
        filter="all"
        includeExcluded={false}
        allowEnglish={true}
        onScanBook={vi.fn()}
        onFilterChange={vi.fn()}
        onIncludeExcludedChange={vi.fn()}
        onAllowEnglishChange={vi.fn()}
        onJump={vi.fn()}
        onAccept={vi.fn()}
        onAcceptAllChapter={vi.fn()}
        onIgnore={vi.fn()}
        onAddBookWord={vi.fn()}
        onAddStudioWord={vi.fn()}
        proofread={{
          hasChapter: true,
          configured: true,
          model: 'qwen2.5:7b',
          running: true,
          force: false,
          batch: { current: 2, total: 4, cachedParagraphs: 1, newIssues: 1, totalIssues: 2 },
          error: '',
          unconfiguredHint: false,
          onForceChange,
          onStart,
          onCancel,
          onDismiss,
        }}
      />
    );

    expect(screen.getByText('Batch 2 / 4')).toBeTruthy();
    expect(screen.getByRole('progressbar', { name: 'Context Proofread progress' })).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(onCancel).toHaveBeenCalledTimes(1);
  });
});
