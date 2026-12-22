import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { clean } from './editorText';
import { cleanMarked, joinSentences, normalize, pieces, type Mark } from './marks';

// Written by the Go code (internal/text/golden_test.go): the page and the server must clean the same way.
const cases = JSON.parse(readFileSync(resolve(__dirname, '../../../internal/text/testdata/marks.json'), 'utf8')) as { text: string; marks: Mark[]; clean: string; want: Mark[] }[];

describe('marks', () => {
  it('clean text and formatting as the server does', () => {
    expect(cases.length).toBeGreaterThan(200);
    for (const c of cases) {
      expect([c.text, c.marks, cleanMarked(c.text, c.marks)]).toEqual([c.text, c.marks, { text: c.clean, marks: c.want }]);
      expect([c.text, clean(c.text)]).toEqual([c.text, c.clean]);
    }
  });

  it('have one normal form', () => {
    expect(normalize('ab cd', [{ t: 'b', s: 0, e: 3 }, { t: 'b', s: 3, e: 5 }])).toEqual([{ t: 'b', s: 0, e: 5 }]);
    expect(normalize('ab cd', [{ t: 'i', s: 2, e: 3 }, { t: 'br', s: 1 }, { t: 'br', s: 5 }, { t: 'br', s: 2 }])).toEqual([{ t: 'br', s: 2 }]);
    expect(normalize('ab', [{ t: 'u' as 'b', s: 0, e: 1 }, { t: 'b', s: 1, e: 9 }, { t: 'b', s: 1, e: 1 }])).toEqual([]);
  });

  it('join the marks of Sentences, also a line break between two', () => {
    expect(joinSentences([{ text: '👍 một.', marks: [{ t: 'b', s: 0, e: 1 }, { t: 'br', s: 6 }] }, { text: 'Hai.', marks: [{ t: 'i', s: 0, e: 4 }] }])).toEqual({
      text: '👍 một. Hai.',
      marks: [{ t: 'b', s: 0, e: 1 }, { t: 'br', s: 6 }, { t: 'i', s: 7, e: 11 }],
    });
    expect(joinSentences([{ text: 'a' }, { text: 'b' }])).toEqual({ text: 'a b', marks: [] });
  });

  it('cut a text into pieces of one format', () => {
    const p = (text: string, bold = false, italic = false, lineBreak = false) => ({ text, bold, italic, lineBreak });
    expect(pieces('👍a bc', [{ t: 'b', s: 1, e: 5 }, { t: 'i', s: 3, e: 4 }, { t: 'br', s: 2 }])).toEqual([p('👍'), p('a', true), p(' ', true, false, true), p('b', true, true), p('c', true)]);
    expect(pieces('ab', [{ t: 'br', s: 2 }])).toEqual([p('ab'), p('', false, false, true)]);
    expect(pieces('')).toEqual([]);
  });
});
