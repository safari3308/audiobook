import { describe, expect, it } from 'vitest';
import { cleanup, screen } from '@testing-library/react';
import type { ChapterText } from '../api/library';
import { renderWithProviders } from '../test/helpers';
import { Reader } from './Reader';

const settings = { size: 'medium', spacing: 'normal' } as unknown as Parameters<typeof Reader>[0]['settings'];
const text: ChapterText = {
  id: 'c',
  paragraphs: [
    // The format starts inside the word "nghiêng"; a line break inside a Sentence and one after it.
    { kind: 'text', sentences: [{ id: 'a', text: '👍 chữ nghiêng đây.', marks: [{ t: 'i', s: 9, e: 13 }, { t: 'br', s: 5 }, { t: 'br', s: 18 }] }, { id: 'b', text: 'Sau.' }] },
    { kind: 'quote', sentences: [{ id: 'c', text: '<script>alert("a&b")</script>', marks: [{ t: 'b', s: 0, e: 29 }] }] },
    { kind: 'quote', sentences: [{ id: 'd', text: 'Hai.' }] },
    { kind: 'break', sentences: [] },
    // A file with a line break at the end of a paragraph and one on a letter: neither shows, and no letter goes.
    { kind: 'text', sentences: [{ id: 'f', text: 'Cuối.', marks: [{ t: 'br', s: 1 }, { t: 'br', s: 5 }] }] },
    { kind: 'quote', sentences: [{ id: 'e', text: 'Ba.' }] },
  ],
};

describe('the reader with formatting', () => {
  it('shows bold, italic, quotes, scene breaks and line breaks', () => {
    const { container } = renderWithProviders(<Reader text={text} activeId="a" settings={settings} />);
    const first = container.querySelector('#s-a')!;
    expect([...first.querySelectorAll('em')].map((e) => e.textContent).join('')).toBe('iêng');
    expect(first.querySelectorAll('br')).toHaveLength(2);
    expect(first.textContent).toBe('👍 chữnghiêng đây.');
    expect(container.querySelector('#s-b')!.textContent).toBe('Sau. ');
    expect(container.querySelector('#s-f')!.textContent).toBe('Cuối. ');
    expect(container.querySelector('#s-f br')).toBeNull();
    // The text is text: no element comes from it.
    expect(container.querySelector('script')).toBeNull();
    expect(container.querySelector('#s-c strong')).toBeTruthy();
    expect(container.querySelector('#s-c')!.textContent).toBe('<script>alert("a&b")</script> ');
    const quotes = container.querySelectorAll('blockquote');
    expect([...quotes].map((q) => q.querySelectorAll('p').length)).toEqual([2, 1]);
    expect(screen.getAllByRole('separator').map((s) => s.textContent)).toEqual(['⁂']);
    cleanup();
  });
});
