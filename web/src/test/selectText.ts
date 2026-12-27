import { act, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

/** The text node and offset of a position in the text of an element. */
function at(element: Node, offset: number): [Node, number] {
  const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
  let left = offset;
  let last: Node = element;
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const length = (node as Text).length;
    if (left <= length) return [node, left];
    left -= length;
    last = node;
  }
  return [last, (last as Text).length ?? 0];
}

/** Selects from one place to another, as a long press and the handles do. Offsets are in the element's text. */
export function selectText(from: Element, start = 0, to: Element = from, end = to.textContent?.trimEnd().length ?? 0) {
  act(() => {
    const range = document.createRange();
    range.setStart(...at(from, start));
    range.setEnd(...at(to, end));
    window.getSelection()?.removeAllRanges();
    window.getSelection()?.addRange(range);
    document.dispatchEvent(new Event('selectionchange'));
  });
}

/** Selects in the Sentence and chooses "Listen from here". */
export async function listenFrom(sentence: RegExp) {
  selectText(screen.getByText(sentence), 0);
  await userEvent.click(await screen.findByRole('button', { name: 'Listen from here' }));
}

export function clearSelection() {
  act(() => {
    window.getSelection()?.removeAllRanges();
    document.dispatchEvent(new Event('selectionchange'));
  });
}
