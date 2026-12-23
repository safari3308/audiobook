import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Paragraph, ReflowChapter } from '../api/books';
import { applied, breaksOf, isTicked, loadReflowChoices, previewRows, reconcile, saveReflowChoices, tickChapter, toggleBreak } from './reflow';

const chapter = (id: string, breaks: number[], version = 'v1'): ReflowChapter => ({ chapter: id, version, breaks, long: 1, paragraphs: 1 });
const a = chapter('a', [2, 4]);
const b = chapter('b', [1]);
const silent = () => false;

beforeEach(() => {
  sessionStorage.clear();
  vi.restoreAllMocks();
});

describe('choices', () => {
  it('leaves Chapters with audio unticked until the author ticks them', () => {
    expect(isTicked({}, a, true)).toBe(false);
    expect(isTicked({}, a, false)).toBe(true);
    expect(isTicked(tickChapter({}, a, true), a, true)).toBe(true);
    expect(isTicked(tickChapter({}, a, false), a, false)).toBe(false);
  });

  it('takes a break out and puts it back', () => {
    const out = toggleBreak({}, a, 2);
    expect(breaksOf(out, a)).toEqual([4]);
    expect(breaksOf(toggleBreak(out, a, 2), a)).toEqual([2, 4]);
  });

  it('sends the ticked Chapters that still have a break', () => {
    expect(applied({}, [a, b], (id) => id === 'b')).toEqual([{ chapter: 'a', version: 'v1', breaks: [2, 4] }]);
    expect(applied(toggleBreak({}, b, 1), [b], silent)).toEqual([]);
    expect(applied(tickChapter({}, a, false), [a], silent)).toEqual([]);
  });

  it('drops the choices of a Chapter whose text changed, inside the preview only', () => {
    const made = tickChapter(tickChapter(tickChapter({}, a, false), b, false), chapter('c', [1]), false);
    const got = reconcile(made, [chapter('a', [3], 'v2')], (id) => id !== 'c');
    expect(Object.keys(got.choices)).toEqual(['c']);
    expect(got.dropped).toBe(2);
    expect(reconcile(made, [a, b, chapter('c', [1])], () => true)).toEqual({ choices: made, dropped: 0 });
  });

  it('keeps them in this browser tab, and survives a blocked or broken storage', () => {
    saveReflowChoices('book', toggleBreak({}, a, 2));
    expect(breaksOf(loadReflowChoices('book'), a)).toEqual([4]);
    sessionStorage.setItem('audiobook.reflowChoices.book', '{');
    expect(loadReflowChoices('book')).toEqual({});
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('full');
    });
    expect(() => saveReflowChoices('book', {})).not.toThrow();
  });
});

describe('previewRows', () => {
  const s = (text: string) => ({ id: text, text });
  const paragraphs: Paragraph[] = [
    { kind: 'heading', sentences: [s('H')] },
    { kind: 'text', sentences: [s('a'), s('b'), s('c'), s('d')] },
    { kind: 'break', sentences: [] },
    { kind: 'text', sentences: [s('e')] },
  ];
  const shape = (removed: number[]) => previewRows(paragraphs, [2, 4], removed).map((r) => [r.kind, r.at ?? null, r.runs.map((run) => [run.back ?? null, run.sentences.map((x) => x.text).join('')])]);

  it('starts a paragraph at each break, counting Sentences from the start of the Chapter', () => {
    expect(shape([])).toEqual([
      ['heading', null, [[null, 'H']]],
      ['text', null, [[null, 'a']]],
      ['text', 2, [[null, 'bc']]],
      ['text', 4, [[null, 'd']]],
      ['break', null, [[null, '']]],
      ['text', null, [[null, 'e']]],
    ]);
  });

  it('joins a paragraph again where a break is taken out, and keeps its mark', () => {
    expect(shape([2])).toEqual([
      ['heading', null, [[null, 'H']]],
      ['text', null, [[null, 'a'], [2, 'bc']]],
      ['text', 4, [[null, 'd']]],
      ['break', null, [[null, '']]],
      ['text', null, [[null, 'e']]],
    ]);
  });
});
