import { describe, expect, it } from 'vitest';
import { selectedText, SELECTED_MAX } from './textSelection';

/** The text as the Reader writes it: a Sentence per span, a space or a line break after each. */
function page(html: string) {
  const root = document.createElement('article');
  root.innerHTML = html;
  document.body.append(root);
  return root;
}
const sentence = (id: string, html: string, after = ' ') => `<span data-sentence="${id}">${html}${after}</span>`;
const text = () =>
  page(
    `<p>${sentence('a', 'Con mèo ngủ.')}${sentence('b', 'Trời <span><em>mưa</em></span> to.')}</p>` +
      `<div>⁂</div><p>${sentence('c', 'Hết rồi.')}</p>`
  );
const leaf = (root: Element, id: string, n = 0) => {
  const walker = document.createTreeWalker(root.querySelector(`[data-sentence="${id}"]`)!, NodeFilter.SHOW_TEXT);
  let node = walker.nextNode()!;
  for (let i = 0; i < n; i++) node = walker.nextNode()!;
  return node;
};
function range(from: [Node, number], to: [Node, number]) {
  const r = document.createRange();
  r.setStart(...from);
  r.setEnd(...to);
  return r;
}

describe('selectedText', () => {
  it('reads a word inside a Sentence', () => {
    const root = text();
    expect(selectedText(range([leaf(root, 'a'), 4], [leaf(root, 'a'), 7]), root)).toEqual({ sentenceId: 'a', sentenceIndex: 0, start: 4, text: 'mèo' });
  });

  it('reads across Sentences and paragraphs, without what is not a Sentence', () => {
    const root = text();
    expect(selectedText(range([leaf(root, 'a'), 8], [leaf(root, 'c'), 3]), root)).toEqual({
      sentenceId: 'a', sentenceIndex: 0, start: 8, text: 'ngủ. Trời mưa to. Hết',
    });
  });

  it('starts in the text order when the selection was made backwards', () => {
    const root = text();
    const selection = window.getSelection()!;
    selection.removeAllRanges();
    selection.setBaseAndExtent(leaf(root, 'c'), 3, leaf(root, 'b'), 0);
    expect(selectedText(selection.getRangeAt(0), root)).toMatchObject({ sentenceId: 'b', sentenceIndex: 1, start: 0, text: 'Trời mưa to. Hết' });
  });

  it('counts through bold and italic', () => {
    const root = text();
    // " to." is the third text node of the second Sentence.
    expect(selectedText(range([leaf(root, 'b', 2), 1], [leaf(root, 'b', 2), 3]), root)).toMatchObject({ sentenceId: 'b', start: 9, text: 'to' });
    expect(selectedText(range([leaf(root, 'b', 1), 1], [leaf(root, 'b', 2), 3]), root)).toMatchObject({ start: 6, text: 'ưa to' });
  });

  it('takes a line break for the space it replaces', () => {
    const root = page(`<p>${sentence('a', 'một<br>hai ba', '<br>')}${sentence('b', 'bốn')}</p>`);
    expect(selectedText(range([leaf(root, 'a', 1), 4], [leaf(root, 'a', 1), 6]), root)).toMatchObject({ start: 8, text: 'ba' });
    expect(selectedText(range([leaf(root, 'a'), 0], [leaf(root, 'b'), 3]), root)).toMatchObject({ start: 0, text: 'một hai ba bốn' });
  });

  it('counts code points outside the basic plane', () => {
    const root = page(sentence('a', '👍👍 chữ 𠀋.'));
    const node = leaf(root, 'a');
    expect(selectedText(range([node, 5], [node, 8]), root)).toMatchObject({ start: 3, text: 'chữ' });
  });

  it('leaves out white space at the start', () => {
    const root = text();
    expect(selectedText(range([leaf(root, 'a'), 3], [leaf(root, 'a'), 8]), root)).toMatchObject({ start: 4, text: 'mèo' });
    // From the space after one Sentence: it begins in the next.
    expect(selectedText(range([leaf(root, 'a'), 12], [leaf(root, 'b'), 4]), root)).toMatchObject({ sentenceId: 'b', start: 0, text: 'Trời' });
  });

  it('is null for nothing but spaces, and for what is outside the text', () => {
    const root = text();
    expect(selectedText(range([leaf(root, 'a'), 3], [leaf(root, 'a'), 4]), root)).toBeNull();
    const outside = document.createElement('p');
    outside.textContent = 'menu';
    document.body.append(outside);
    expect(selectedText(range([outside.firstChild!, 0], [outside.firstChild!, 4]), root)).toBeNull();
  });

  it('ends where the text ends', () => {
    const root = text();
    const after = document.createElement('button');
    after.textContent = 'Play';
    document.body.append(after);
    expect(selectedText(range([leaf(root, 'c'), 4], [after.firstChild!, 4]), root)).toMatchObject({ sentenceId: 'c', text: 'rồi.' });
    expect(selectedText(range([document.body, 0], [leaf(root, 'a'), 3]), root)).toMatchObject({ sentenceId: 'a', start: 0, text: 'Con' });
    // The ends may name elements rather than text nodes.
    const all = document.createRange();
    all.selectNodeContents(root.querySelector('[data-sentence="b"]')!);
    expect(selectedText(all, root)).toMatchObject({ sentenceId: 'b', start: 0, text: 'Trời mưa to.' });
  });

  it('keeps at most 200 code points', () => {
    const root = page(sentence('a', '𠀋'.repeat(151)) + sentence('b', 'x '.repeat(400)) + sentence('c', 'y'.repeat(100)));
    const all = document.createRange();
    all.selectNodeContents(root);
    const kept = selectedText(all, root)!.text;
    expect(Array.from(kept)).toHaveLength(SELECTED_MAX - 1); // the cut ends in a space, which is dropped
    expect(kept.startsWith('𠀋'.repeat(151) + ' x x')).toBe(true);
  });
});
