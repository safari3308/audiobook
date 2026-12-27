// What a Listener has selected in the Chapter text. The text is made of Sentence elements marked with
// `data-sentence`; bold and line breaks split one over several nodes. Positions count code points (ADR-0009).

/** The most that is kept of the selected words, in code points. */
export const SELECTED_MAX = 200;

export interface SelectedText {
  /** The Sentence in which the selection begins. */
  sentenceId: string;
  /** Its place in the order of the text. */
  sentenceIndex: number;
  /** Where the selection begins in that Sentence, in code points. */
  start: number;
  /** The selected words, white space made single and trimmed, at most `SELECTED_MAX` code points. */
  text: string;
}

export const SENTENCE = '[data-sentence]';

/** The text nodes and line breaks of a Sentence, in order. A line break stands for the space it replaces. */
function leaves(sentence: Element): (Text | Element)[] {
  const walker = sentence.ownerDocument.createTreeWalker(sentence, NodeFilter.SHOW_TEXT | NodeFilter.SHOW_ELEMENT);
  const out: (Text | Element)[] = [];
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    if (node.nodeType === Node.TEXT_NODE) out.push(node as Text);
    else if ((node as Element).tagName === 'BR') out.push(node as Element);
  }
  return out;
}

/** The part of one Sentence inside the range, and how many code points of the Sentence stand before it. */
function part(sentence: Element, range: Range): { before: number; text: string } {
  let before = '';
  let text = '';
  for (const node of leaves(sentence)) {
    if (node.nodeType !== Node.TEXT_NODE) {
      const parent = node.parentNode as Node;
      const at = Array.prototype.indexOf.call(parent.childNodes, node) as number;
      if (range.comparePoint(parent, at) === 0 && range.comparePoint(parent, at + 1) === 0) text += ' ';
      else if (!text) before += ' ';
      continue;
    }
    const value = (node as Text).data;
    const startsHere = node === range.startContainer;
    const endsHere = node === range.endContainer;
    // A boundary in another node puts this one wholly inside or wholly outside.
    const inside = startsHere || endsHere || range.comparePoint(node, 0) === 0;
    if (!inside) {
      if (!text) before += value;
      continue;
    }
    const from = startsHere ? range.startOffset : 0;
    const to = endsHere ? range.endOffset : value.length;
    if (!text) before += value.slice(0, from);
    text += value.slice(from, to);
  }
  return { before: Array.from(before).length, text };
}

/**
 * The selection the range makes in the text of `container`; what reaches outside the text is left out. Null when
 * no more than white space is selected.
 */
export function selectedText(range: Range, container: Element): SelectedText | null {
  let first: Omit<SelectedText, 'text'> | null = null;
  let words = '';
  const sentences = container.querySelectorAll(SENTENCE);
  for (let i = 0; i < sentences.length; i++) {
    const sentence = sentences[i];
    if (!range.intersectsNode(sentence)) {
      if (first) break;
      continue;
    }
    const { before, text } = part(sentence, range);
    if (!first) {
      const space = text.length - text.trimStart().length;
      if (space === text.length) continue;
      first = { sentenceId: sentence.getAttribute('data-sentence') ?? '', sentenceIndex: i, start: before + Array.from(text.slice(0, space)).length };
    }
    words += text;
    // Enough for what is kept, however long the selection is.
    if (words.length > SELECTED_MAX * 4) break;
  }
  if (!first) return null;
  const text = Array.from(words.replace(/\s+/g, ' ').trim()).slice(0, SELECTED_MAX).join('').trimEnd();
  return { ...first, text };
}
