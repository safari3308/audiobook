const MAX_CODE_POINTS = 48;
const EDGES = /^[^\p{L}\p{Nd}\p{M}]+|[^\p{L}\p{Nd}\p{M}]+$/gu;
const WORD = "[\\p{L}\\p{M}\\p{Nd}'’-]+";
// One word in English; a Vietnamese word has up to three syllables.
const SHAPE = {
  en: new RegExp(`^${WORD}$`, 'u'),
  vi: new RegExp(`^${WORD}(?: ${WORD}){0,2}$`, 'u'),
};

/** Whether the dictionary takes these words: the rule of spec 009, FR-2, as `internal/dictionary` applies it. */
export function takesLookup(lang: 'en' | 'vi', words: string): boolean {
  const word = words.normalize('NFC').trim().replace(EDGES, '').toLowerCase().normalize('NFC');
  return /\p{L}/u.test(word) && Array.from(word).length <= MAX_CODE_POINTS && SHAPE[lang].test(word);
}
