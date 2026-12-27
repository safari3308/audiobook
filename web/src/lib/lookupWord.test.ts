import { describe, expect, it } from 'vitest';
import { takesLookup } from './lookupWord';

// The cases of internal/dictionary's TestNormalize (spec 009, FR-2).
describe('takesLookup', () => {
  it.each([
    ['en', '  Run, '],
    ['en', '“Don’t”'],
    ['en', 'well-known'],
    ['vi', 'Con mèo'],
    ['vi', 'mèo.'],
    ['vi', 'e\u0302\u0301'],
    ['vi', 'xe đạp cũ'],
    ['en', 'a'.repeat(48)],
  ] as const)('takes %s %j', (lang, words) => expect(takesLookup(lang, words)).toBe(true));

  it.each([
    ['vi', 'Con  mèo'],
    ['en', ''],
    ['en', '...'],
    ['en', '12345'],
    ['en', '\u0301'],
    ['en', 'a b'],
    ['en', 'a/b'],
    ['vi', 'a b c d'],
    ['en', 'a'.repeat(49)],
    ['en', 'a\u0000b'],
  ] as const)('refuses %s %j', (lang, words) => expect(takesLookup(lang, words)).toBe(false));
});
