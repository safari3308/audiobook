import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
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
const stops = () => [...document.querySelectorAll('[tabindex="0"]')].map((e) => e.id);

beforeEach(() => {
  drawn.n = 0;
});

describe('Reader', () => {
  it('is plain text with one Tab stop, and a tap does nothing', async () => {
    const onChoose = vi.fn();
    render(<Reader text={text} activeId={null} settings={settings} onChoose={onChoose} />);
    expect(screen.queryByRole('button')).toBeNull();
    expect(stops()).toEqual(['s-a']);
    await userEvent.click(span('b'));
    expect(onChoose).not.toHaveBeenCalled();
  });

  it('moves between Sentences with Left and Right, and opens the menu with Enter', async () => {
    const onChoose = vi.fn();
    render(<Reader text={text} activeId={null} settings={settings} onChoose={onChoose} />);
    await userEvent.tab();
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
    render(<Reader text={text} activeId="e" settings={settings} />);
    expect(stops()).toEqual(['s-e']);
    expect(fireEvent.keyDown(span('e'), { key: 'Enter' })).toBe(false); // no menu here
  });

  it('redraws only the Sentences an audio position or the keyboard concerns', async () => {
    const view = render(<Reader text={text} activeId="b" settings={settings} />);
    expect(drawn.n).toBe(6);
    drawn.n = 0;
    view.rerender(<Reader text={text} activeId="c" settings={settings} />);
    expect(drawn.n).toBe(2);
    drawn.n = 0;
    view.rerender(<Reader text={text} activeId="c" settings={settings} onChoose={() => {}} />);
    expect(drawn.n).toBe(0);
    span('c').focus();
    await userEvent.keyboard('{ArrowRight}');
    expect(drawn.n).toBe(2);
  });
});
