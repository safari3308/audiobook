import { useRef } from 'react';
import { act, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import { activateLocale } from '../../i18n';
import type { Block } from '../../lib/editorText';
import { FastChapterView } from './FastChapterView';
import type { FindMarks } from './extensions';

beforeEach(() => activateLocale('en'));

function Harness({
  blocks,
  find = { re: null, active: null },
  reveal = 0,
  canSplitAt = (i) => i > 0 && blocks[i]?.kind !== 'break',
  onSplitAt = vi.fn(),
  busy = false,
  frozen = false,
}: {
  blocks: Block[];
  find?: FindMarks;
  reveal?: number;
  canSplitAt?: (index: number) => boolean;
  onSplitAt?: (index: number) => void;
  busy?: boolean;
  frozen?: boolean;
}) {
  const scroller = useRef<HTMLDivElement>(null);
  return (
    <I18nProvider i18n={i18n}>
      <div ref={scroller} data-testid="scroller" className="h-[800px] overflow-y-auto">
        <FastChapterView
          blocks={blocks}
          scrollElement={scroller}
          find={find}
          reveal={reveal}
          canSplitAt={canSplitAt}
          onSplitAt={onSplitAt}
          busy={busy}
          frozen={frozen}
        />
      </div>
    </I18nProvider>
  );
}

describe('FastChapterView', () => {
  it('virtualizes large chapters without creating a nested vertical scroller', () => {
    const blocks: Block[] = Array.from({ length: 500 }, (_, i) => ({
      kind: 'text',
      text: `Paragraph ${i + 1}`,
    }));
    render(<Harness blocks={blocks} />);

    const view = screen.getByTestId('fast-chapter-view');
    expect(view.className).not.toContain('overflow-y-auto');
    const renderedRows = view.querySelectorAll('[data-index]');
    expect(renderedRows.length).toBeGreaterThan(0);
    expect(renderedRows.length).toBeLessThan(500);
  });

  it('preserves heading, quote, scene break, text, and inline formatting marks', () => {
    const blocks: Block[] = [
      { kind: 'heading', text: 'Part One' },
      {
        kind: 'text',
        text: 'Bold italic break here',
        marks: [
          { t: 'b', s: 0, e: 4 },
          { t: 'i', s: 5, e: 11 },
          { t: 'br', s: 11 },
        ],
      },
      { kind: 'quote', text: 'A quoted line.' },
      { kind: 'break', text: '' },
    ];
    render(<Harness blocks={blocks} />);

    expect(screen.getByRole('heading', { level: 2, name: 'Part One' })).toBeTruthy();
    expect(screen.getByText('Bold').closest('strong')).toBeTruthy();
    expect(screen.getByText('italic').closest('em')).toBeTruthy();
    expect(document.querySelector('br')).toBeTruthy();
    expect(screen.getByText('A quoted line.').closest('blockquote')).toBeTruthy();
    expect(screen.getByRole('separator').textContent).toBe('⁂');
  });

  it('highlights regex matches with <mark> while keeping inline formatting and marks active row', () => {
    const blocks: Block[] = [
      { kind: 'text', text: 'Alpha beta', marks: [{ t: 'b', s: 0, e: 10 }] },
      { kind: 'text', text: 'Gamma delta' },
    ];
    const re = /alpha|gamma/gi;
    const { rerender } = render(
      <Harness blocks={blocks} find={{ re, active: 1 }} reveal={1} />,
    );

    const marks = Array.from(document.querySelectorAll('mark'));
    expect(marks.map((m) => m.textContent)).toEqual(['Alpha', 'Gamma']);
    // Inline bold mark is preserved inside <mark> and outside it.
    expect(marks[0].querySelector('strong')).toBeTruthy();

    const row0 = document.querySelector('[data-index="0"]');
    const row1 = document.querySelector('[data-index="1"]');
    expect(row0?.querySelector('.find-current')).toBeNull();
    expect(row1?.classList.contains('find-current')).toBe(false);
    const activeInner = row1?.querySelector('.find-current');
    expect(activeInner).toBeTruthy();
    expect(activeInner?.classList.contains('ring-2')).toBe(true);

    // Without a regex, active does not add find-current.
    rerender(<Harness blocks={blocks} find={{ re: null, active: 1 }} reveal={1} />);
    expect(document.querySelector('.find-current')).toBeNull();
  });

  it('renders Split chapter here only on splittable rows and disables it when busy or frozen', async () => {
    const onSplitAt = vi.fn();
    const blocks: Block[] = [
      { kind: 'text', text: 'First' },
      { kind: 'break', text: '' },
      { kind: 'text', text: 'Second' },
    ];
    const { rerender } = render(<Harness blocks={blocks} onSplitAt={onSplitAt} />);

    const buttons = screen.getAllByRole('button', { name: 'Split chapter here' });
    expect(buttons).toHaveLength(1);
    const row2 = document.querySelector('[data-index="2"]') as HTMLElement;
    expect(within(row2).getByRole('button', { name: 'Split chapter here' })).toBeTruthy();

    await userEvent.click(buttons[0]);
    expect(onSplitAt).toHaveBeenCalledTimes(1);
    expect(onSplitAt).toHaveBeenCalledWith(2);

    rerender(<Harness blocks={blocks} onSplitAt={onSplitAt} busy />);
    expect((screen.getByRole('button', { name: 'Split chapter here' }) as HTMLButtonElement).disabled).toBe(true);

    rerender(<Harness blocks={blocks} onSplitAt={onSplitAt} frozen />);
    expect((screen.getByRole('button', { name: 'Split chapter here' }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('scrolls the virtualizer when reveal changes for an active match', () => {
    const blocks: Block[] = Array.from({ length: 500 }, (_, i) => ({
      kind: 'text',
      text: `Line ${i}`,
    }));
    const re = /Line 250/gi;
    const { rerender } = render(<Harness blocks={blocks} find={{ re: null, active: null }} reveal={0} />);

    const scroller = screen.getByTestId('scroller');
    const scrollToSpy = vi.fn();
    Object.defineProperty(scroller, 'scrollTo', { configurable: true, value: scrollToSpy });

    act(() => {
      rerender(<Harness blocks={blocks} find={{ re, active: 250 }} reveal={1} />);
    });

    expect(scrollToSpy).toHaveBeenCalled();
  });
});
