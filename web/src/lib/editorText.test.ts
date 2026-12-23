import { describe, expect, it , vi } from 'vitest';
import type { OpenChapter } from '../api/books';
import { changedParagraphs, clean, docOf, draftKey, draftOf, hasText, pasteParagraphs, payloadOf, savedAs, savedIndex, type Block, type Draft } from './editorText';

const chapter = (headingTitle: boolean, title: string, ...paragraphs: [string, ...string[]][]): OpenChapter => ({
  id: 'c', title, excluded: false, version: 'v', headingTitle,
  paragraphs: paragraphs.map(([kind, ...sentences]) => ({ kind: kind as 'text', sentences: sentences.map((text, i) => ({ id: String(i), text })) })),
});

/** A small generator: random text from Vietnamese words, spaces and punctuation. */
function random(seed: number) {
  let s = seed;
  const next = (n: number) => {
    s = (s * 48271) % 0x7fffffff;
    return s % n;
  };
  const words = ['trời', 'mưa.', ' ', '  ', 'Tôi', '24/7', '/', '“Hết”', '…', 'ữ', '', '🙂', 'a\u00a0b'];
  const text = () => Array.from({ length: next(8) }, () => words[next(words.length)]).join(' ');
  const blocks = (): Block[] => Array.from({ length: next(6) }, () => ({ kind: next(4) === 0 ? 'heading' : 'text', text: text() }));
  return { next, text, blocks };
}

describe('editor document', () => {
  it('gives back every block unchanged', () => {
    for (let seed = 1; seed <= 500; seed++) {
      const blocks = random(seed).blocks();
      const want = blocks.length ? blocks : [{ kind: 'text', text: '' }];
      expect(docOf(blocks).content!.map((n) => ({ kind: n.type === 'heading' ? 'heading' : 'text', text: (n.content ?? []).map((t) => t.text).join('') }))).toEqual(want);
    }
  });

  it('splits an opening heading that gives the title off into the title line', () => {
    expect(draftOf(chapter(true, 'Một', ['heading', 'Một:'], ['text', 'A.', 'B.']))).toEqual({ title: 'Một:', readAloud: true, paragraphs: [{ kind: 'text', text: 'A. B.' }] });
    expect(draftOf(chapter(false, 'Một', ['heading', 'Khác']))).toEqual({ title: 'Một', readAloud: false, paragraphs: [{ kind: 'heading', text: 'Khác' }] });
  });
});

describe('clean', () => {
  it('does what the server does with typed text', () => {
    expect(clean('  A\u00a0b\u00ad\u200b \n c[12]  [1234]\u0007 ')).toBe('A b c [1234]');
    expect(clean('e\u0302')).toBe('ê');
  });
});

describe('saving rules', () => {
  const draft: Draft = { title: ' Một ', readAloud: false, paragraphs: [{ kind: 'text', text: 'A  b' }, { kind: 'text', text: '  ' }] };

  it('sees no change in spaces and empty paragraphs', () => {
    expect(draftKey(draft)).toBe(draftKey({ title: 'Một', readAloud: false, paragraphs: [{ kind: 'text', text: 'A b' }] }));
    expect(draftKey(draft)).not.toBe(draftKey({ ...draft, readAloud: true }));
    expect(draftKey(draft)).not.toBe(draftKey({ ...draft, paragraphs: [{ kind: 'heading', text: 'A b' }] }));
  });

  it('keeps the last title while the line is empty', () => {
    expect(payloadOf({ ...draft, title: '  ' }, 'v', 'Cũ')).toEqual({ base: 'v', title: 'Cũ', readAloud: false, paragraphs: [{ kind: 'text', text: 'A  b' }], formatted: true, keep: false });
    expect(hasText({ ...draft, paragraphs: [] })).toBe(false);
    expect(hasText({ ...draft, paragraphs: [], readAloud: true })).toBe(true);
  });

  it('recognises its own save in the present chapter', () => {
    const save = payloadOf(draft, 'v', 'Một');
    expect(savedAs(save, chapter(false, 'Một', ['text', 'A b']))).toBe(true);
    expect(savedAs(save, chapter(false, 'Hai', ['text', 'A b']))).toBe(false);
    expect(savedAs(save, chapter(false, 'Một', ['text', 'A c']))).toBe(false);
    expect(savedAs(save, chapter(false, 'Một', ['heading', 'A b']))).toBe(false);
    expect(savedAs(save, chapter(false, 'Một', ['text', 'A b'], ['text', 'C']))).toBe(false);
    expect(savedAs(save, chapter(true, 'Một', ['heading', 'Một'], ['text', 'A b']))).toBe(false);
    expect(savedAs({ ...save, readAloud: true, title: 'Chương 5:' }, chapter(true, 'Chương 5', ['heading', 'Chương 5:'], ['text', 'A b']))).toBe(true);
  });

  it('counts saved paragraphs, not empty blocks', () => {
    const blocks: Block[] = [{ kind: 'text', text: 'a' }, { kind: 'text', text: ' ' }, { kind: 'text', text: 'b' }];
    expect(savedIndex(blocks, 2, false)).toBe(1);
    expect(savedIndex(blocks, 2, true)).toBe(2);
  });
});

describe('pasteParagraphs', () => {
  it('separates by blank lines when there are any, else by every line', () => {
    expect(pasteParagraphs('a\r\nb\r\n\r\nc')).toEqual(['a b', 'c']);
    expect(pasteParagraphs('a\nb\n  \n\n c\t d ')).toEqual(['a b', 'c  d']);
    expect(pasteParagraphs('a\nb\n')).toEqual(['a', 'b']);
    expect(pasteParagraphs(' one line ')).toEqual(['one line']);
    expect(pasteParagraphs('\n \n')).toEqual([]);
  });

  it('loses no word', () => {
    for (let seed = 1; seed <= 300; seed++) {
      const r = random(seed);
      const text = Array.from({ length: r.next(5) }, () => r.text()).join(['\n', '\n\n', '\r\n'][r.next(3)]);
      const words = (s: string) => s.split(/[^\S\u00a0]+/).filter(Boolean);
      expect(words(pasteParagraphs(text).join(' '))).toEqual(words(text));
    }
  });
});

describe('changedParagraphs', () => {
  const t = (...texts: string[]): Block[] => texts.map((text) => ({ kind: 'text', text }));
  it('marks only what is not there any more', () => {
    expect(changedParagraphs(t('a', 'b', 'c'), t('x', 'a', 'c'))).toEqual([false, true, false]);
    expect(changedParagraphs(t('a', 'b'), t())).toEqual([true, true]);
    expect(changedParagraphs([{ kind: 'heading', text: 'a' }], t('a'))).toEqual([true]);
  });
});

describe('comparing a long Chapter', () => {
  it('needs memory only for the part that differs', () => {
    const blocks = Array.from({ length: 12_000 }, (_, i) => ({ kind: 'text' as const, text: `p${i}` }));
    const present = blocks.map((b, i) => (i === 6000 ? { ...b, text: 'x' } : b));
    const made: number[] = [];
    const Real = Uint32Array;
    vi.stubGlobal(
      'Uint32Array',
      class extends Real {
        constructor(n: number) {
          made.push(n);
          super(n);
        }
      }
    );
    const changed = changedParagraphs(blocks, present);
    vi.unstubAllGlobals();
    expect(changed.flatMap((c, i) => (c ? [i] : []))).toEqual([6000]);
    expect(made.reduce((a, b) => a + b, 0)).toBeLessThan(100);
  });
});

describe('comparing while typing', () => {
  it('cleans only the paragraph that changed', () => {
    const paragraphs = Array.from({ length: 1000 }, (_, i) => ({ kind: 'text' as const, text: `kept ${i}` }));
    const draft = { title: 'T', readAloud: false, paragraphs };
    draftKey(draft);
    const normalize = vi.spyOn(String.prototype, 'normalize');
    draftKey({ ...draft, paragraphs: paragraphs.map((p, i) => (i === 500 ? { ...p, text: `${p.text}!` } : p)) });
    expect(normalize).toHaveBeenCalledTimes(1);
    normalize.mockRestore();
  });
});

describe('comparing two long texts that differ from end to end', () => {
  it('does not build a table of them', () => {
    const text = (t: string) => ({ kind: 'text' as const, text: t });
    const old = Array.from({ length: 12_000 }, (_, i) => text(`p ${i}`));
    const present = [text('first'), ...old.slice(1, -1), text('last')];
    const tables = vi.spyOn(globalThis, 'Uint32Array');
    const changed = changedParagraphs(old, present);
    expect(tables).not.toHaveBeenCalled();
    expect(changed.flatMap((c, i) => (c ? [i] : []))).toEqual([0, 11_999]);
    tables.mockRestore();
  });
});
