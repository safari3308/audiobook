import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '../test/helpers';
import type { ChapterText } from '../api/library';
import { Reader } from './Reader';

// Every Sentence here has formatting, so each one that is drawn asks for its text once.
const drawn = vi.hoisted(() => ({ n: 0 }));
vi.mock('./MarkedText', async (original) => {
  const real = await original<typeof import('./MarkedText')>();
  return {
    ...real,
    between: (...args: Parameters<typeof real.between>) => {
      drawn.n++;
      return real.between(...args);
    },
  };
});

const settings = { size: 'medium', spacing: 'normal' } as unknown as Parameters<typeof Reader>[0]['settings'];
const marked = (id: string) => ({ id, text: `Câu ${id}.`, marks: [{ t: 'b' as const, s: 0, e: 3 }] });
const text: ChapterText = {
  id: 'c',
  paragraphs: [
    { kind: 'text', sentences: ['a', 'b', 'c'].map(marked) },
    { kind: 'text', sentences: ['d', 'e', 'f'].map(marked) },
  ],
};
const span = (id: string) => document.getElementById(`s-${id}`)!;
const reader = (activeId: string, onChoose?: (id: string) => void) => (
  <I18nProvider i18n={i18n}>
    <Reader text={text} activeId={activeId} settings={settings} onChoose={onChoose} />
  </I18nProvider>
);
const stops = () => [...document.querySelectorAll('[tabindex="0"]')].map((e) => e.id);

beforeEach(() => {
  drawn.n = 0;
});

describe('Reader', () => {
  it('is plain text with one Tab stop, and a tap does nothing', async () => {
    const onChoose = vi.fn();
    renderWithProviders(<Reader text={text} activeId={null} settings={settings} onChoose={onChoose} />);
    expect(screen.getAllByRole('button').map((b) => b.textContent)).toEqual(['Sentences as buttons']);
    expect(stops()).toEqual(['s-a']);
    await userEvent.click(span('b'));
    expect(onChoose).not.toHaveBeenCalled();
  });

  it('moves between Sentences with Left and Right, and opens the menu with Enter', async () => {
    const onChoose = vi.fn();
    renderWithProviders(<Reader text={text} activeId={null} settings={settings} onChoose={onChoose} />);
    await userEvent.tab();
    await userEvent.tab(); // past the button for screen readers
    expect(document.activeElement).toBe(span('a'));
    await userEvent.keyboard('{ArrowLeft}');
    expect(document.activeElement).toBe(span('a'));
    await userEvent.keyboard('{ArrowRight}{ArrowRight}{ArrowRight}');
    expect(document.activeElement).toBe(span('d')); // across the paragraphs
    expect(stops()).toEqual(['s-d']);
    await userEvent.keyboard('{ArrowLeft}{Enter}');
    expect(onChoose.mock.calls).toEqual([['c']]);
    await userEvent.keyboard(' ');
    expect(onChoose).toHaveBeenCalledTimes(1);
    // Up and Down, and a key with Alt, are left to the browser.
    expect(fireEvent.keyDown(span('c'), { key: 'ArrowDown' })).toBe(true);
    expect(fireEvent.keyDown(span('c'), { key: 'ArrowRight', altKey: true })).toBe(true);
    await userEvent.tab();
    expect(document.activeElement).toBe(document.body);
  });

  it('puts the Tab stop on the Sentence being heard', () => {
    renderWithProviders(<Reader text={text} activeId="e" settings={settings} />);
    expect(stops()).toEqual(['s-e']);
    expect(fireEvent.keyDown(span('e'), { key: 'Enter' })).toBe(false); // no menu here
  });

  it('redraws only the Sentences an audio position or the keyboard concerns', async () => {
    const view = render(reader('b'));
    expect(drawn.n).toBe(6);
    drawn.n = 0;
    view.rerender(reader('c'));
    expect(drawn.n).toBe(2);
    drawn.n = 0;
    view.rerender(reader('c', () => {}));
    expect(drawn.n).toBe(0);
    span('c').focus();
    await userEvent.keyboard('{ArrowRight}');
    expect(drawn.n).toBe(2);
  });

  it('makes every Sentence a button for a screen reader that asks, without a Tab stop for each', async () => {
    const onChoose = vi.fn();
    renderWithProviders(<Reader text={text} activeId={null} settings={settings} onChoose={onChoose} />);
    const toggle = screen.getByRole('button', { name: 'Sentences as buttons' });
    expect(toggle.getAttribute('aria-pressed')).toBe('false');
    await userEvent.click(toggle);
    expect(toggle.getAttribute('aria-pressed')).toBe('true');
    expect(screen.getAllByRole('button')).toHaveLength(7);
    expect(stops()).toEqual(['s-a']);
    fireEvent.click(span('e')); // what a screen reader's activation sends
    expect(onChoose.mock.calls).toEqual([['e']]);
    span('b').focus();
    await userEvent.keyboard(' {Enter}');
    expect(onChoose.mock.calls).toEqual([['e'], ['b'], ['b']]);
    await userEvent.click(toggle);
    expect(screen.getAllByRole('button')).toHaveLength(1);
  });

  it('offers no buttons where there is no menu', () => {
    renderWithProviders(<Reader text={text} activeId={null} settings={settings} />);
    expect(screen.queryByRole('button')).toBeNull();
  });
});

describe('the sign of a Bookmark', () => {
  it('adds nothing to the text of the Sentence, and redraws only that one', () => {
    const view = renderWithProviders(reader('a'));
    const before = [span('b').textContent, span('b').childElementCount];
    view.unmount();
    const { rerender } = render(reader('a'));
    drawn.n = 0;
    rerender(
      <I18nProvider i18n={i18n}>
        <Reader text={text} activeId="a" settings={settings} marked={new Set(['b'])} />
      </I18nProvider>
    );
    // Only drawn by the styles: an element or a text in the Sentence disturbs the selection of words on phones.
    expect(span('b').getAttribute('data-bookmarked')).toBe('Bookmarked');
    expect([span('b').textContent, span('b').childElementCount]).toEqual(before);
    expect(span('a').hasAttribute('data-bookmarked')).toBe(false);
    expect(drawn.n).toBeLessThanOrEqual(2);
  });
});
