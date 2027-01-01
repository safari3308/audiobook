import { beforeEach, describe, expect, it } from 'vitest';
import { activateLocale, i18n } from '../i18n';
import { entry } from '../test/fakeEventSource';
import { clip, consoleMessage, MAX_MESSAGE } from './consoleMessage';
import { consoleText, filterEntries, loadFilters, loadSeen, saveSeen, markSeen, seenUpTo, defaultFilters } from './consoleView';

beforeEach(() => {
  activateLocale('en');
  localStorage.clear();
});

const say = (kind: string, extra = {}) => consoleMessage(i18n, entry({ seq: 1, kind, ...extra }));

describe('consoleMessage', () => {
  it.each([
    ['job-started', {}, 'Narration started.'],
    ['chunk-done', { chunk: 1, chunks: 2, text: 'A.' }, 'Narrated passage 1 of 2: A.'],
    ['chunk-done', { chunk: 1, chunks: 2, text: 'A.', cached: true }, 'Passage 1 of 2 taken from cache: A.'],
    ['chapter-done', {}, 'Chapter narrated.'],
    ['chapter-failed', { error: 'boom' }, 'Chapter failed: boom'],
    ['job-ended', { state: 'done' }, 'Narration finished.'],
    ['job-ended', { state: 'cancelled' }, 'Narration paused.'],
    ['job-ended', { state: 'failed', count: 2 }, 'Narration ended, 2 chapters failed.'],
    ['tts-unreachable', { source: 'tts', count: 503 }, 'The TTS service is not available (status 503).'],
    ['tts-unreachable', { source: 'tts' }, 'The TTS service is not reachable'],
    ['tts-reachable', {}, 'The TTS service is reachable again.'],
    ['tts-refused', { count: 401 }, 'The TTS service refused the access token (status 401).'],
    ['tts-retry', { chunk: 3, attempt: 2, error: 'reset' }, 'Trying passage 3 again (attempt 2): reset'],
    ['audio-cleared', { count: 3 }, 'Audio of 3 chapters cleared.'],
    ['audio-cleared', { chapterId: 'c', count: 1 }, 'Audio of the chapter cleared.'],
    ['audio-clear-failed', { error: 'x' }, 'Audio could not be cleared: x'],
    ['cache-cleared', { bytes: 2048 }, 'Chunk cache cleared (2.0 KB).'],
    ['cache-clear-failed', { error: 'x' }, 'The chunk cache could not be cleared: x'],
    ['import-started', { name: 'a.epub' }, 'Import of a.epub started.'],
    ['import-done', { name: 'a.epub', count: 4 }, 'Imported, 4 chapters found. (a.epub)'],
    ['import-failed', { name: 'a.epub', error: 'bad' }, 'Import of a.epub failed: bad'],
    ['import-failed', { error: 'bad' }, 'Import failed: bad'],
    ['import-cancelled', { name: 'a.epub' }, 'Import of a.epub was cancelled.'],
    ['split', { source: 'text', count: 2 }, 'Chapter split, 2 new chapters.'],
    ['split', { source: 'text', state: 'failed', error: 'stale' }, 'Split failed: stale'],
    ['split-undone', {}, 'Split undone.'],
    ['split-undone', { source: 'text', state: 'failed' }, 'Undoing the split failed'],
    ['split-book', { source: 'text', count: 1 }, 'Book split into 1 new book.'],
    ['split-book', { source: 'text', count: 3 }, 'Book split into 3 new books.'],
    ['split-book', { source: 'text', state: 'failed', error: 'disk full' }, 'Splitting the book failed: disk full'],
    ['merge', {}, 'Merged with the next chapter.'],
    ['bulk-split', { count: 1 }, 'Split at headings, 1 new chapter.'],
    ['bulk-split-undone', { count: 1000, skipped: 1 }, 'Split at headings undone: 1,000 restored, 1 skipped.'],
    ['reflow', { count: 1 }, 'Reflowed 1 chapter.'],
    ['reflow-undone', { count: 2, skipped: 0 }, 'Reflow undone: 2 restored, 0 skipped.'],
    ['chapter-deleted', {}, 'Chapter deleted.'],
    ['version-restored', { count: 3 }, 'Version 3 restored.'],
    ['markdown-applied', { source: 'text' }, 'Markdown applied.'],
    ['markdown-applied', { source: 'text', state: 'failed', error: 'conflict' }, 'Applying Markdown failed: conflict'],
    ['spellcheck-applied', { source: 'text', count: 1 }, 'Spell check applied 1 fix.'],
    ['spellcheck-applied', { source: 'text', count: 3 }, 'Spell check applied 3 fixes.'],
    ['spellcheck-applied', { source: 'text', state: 'failed', error: 'conflict' }, 'Applying spell check fixes failed: conflict'],
    ['proofread-started', { source: 'text' }, 'Context proofread started.'],
    ['proofread-started', { source: 'text', name: 'qwen2.5:7b' }, 'Context proofread started (qwen2.5:7b).'],
    ['proofread-batch', { source: 'text', chunk: 2, chunks: 5, count: 1, skipped: 3 }, 'Context proofread batch 2 of 5 (1 new, 3 cached).'],
    ['proofread-done', { source: 'text', total: 1 }, 'Context proofread finished: 1 issue.'],
    ['proofread-done', { source: 'text', total: 4 }, 'Context proofread finished: 4 issues.'],
    ['proofread-cancelled', { source: 'text' }, 'Context proofread cancelled.'],
    ['proofread-failed', { source: 'text', state: 'failed', error: 'timeout' }, 'Context proofread failed: timeout'],
    ['introduction-rewritten', {}, 'Introduction rewritten.'],
    ['publish-started', {}, 'Publish started.'],
    ['publish-checked', { count: 7, bytes: 2048 }, 'Book checked: 7 files, 2.0 KB.'],
    ['publish-files', { count: 2, skipped: 5, bytes: 2048 }, 'Files to send: 2, already on Hosting: 5 (2.0 KB).'],
    ['publish-retry', { attempt: 2, error: 'x' }, 'Publishing, attempt 2: x'],
    ['publish-done', { count: 2, total: 7, bytes: 2048 }, 'Published: 2 of 7 files sent, 2.0 KB.'],
    ['publish-failed', { error: 'x' }, 'Publish failed: x'],
    ['publish-cancelled', {}, 'Publish cancelled.'],
    ['publish-conflict', {}, 'The book is already on Hosting. Nothing was sent.'],
    ['publish-unpublished', {}, 'Book removed from Hosting.'],
    ['publish-unpublish-failed', { error: 'x' }, 'Unpublish failed: x'],
    ['export-done', { count: 2, bytes: 2048 }, 'EPUB exported: 2 chapters, 2.0 KB.'],
    ['export-failed', { error: 'x' }, 'Export failed: x'],
    ['export-cancelled', {}, 'Export cancelled.'],
    ['studio-started', { name: '1.2.3' }, 'Studio started, version 1.2.3.'],
    ['request-failed', { name: 'GET /x', error: 'y' }, 'A request failed inside Studio (GET /x): y'],
    ['something-new', { error: 'y' }, 'something-new: y'],
  ])('%s %o', (kind, extra, want) => {
    expect(say(kind, extra)).toBe(want);
  });

  it('is at most 500 characters and never cuts one in half', () => {
    const long = say('chapter-failed', { error: '𝔘'.repeat(600) });
    expect(Array.from(long)).toHaveLength(MAX_MESSAGE);
    expect(long.endsWith('𝔘…')).toBe(true);
    expect(clip('abc', 3)).toBe('abc');
  });
});

describe('consoleView', () => {
  const list = [
    entry({ seq: 1, kind: 'export-done', source: 'export', bookId: 'a' }),
    entry({ seq: 2, kind: 'tts-unreachable', source: 'tts', level: 'error' }),
    entry({ seq: 3, kind: 'publish-failed', source: 'publish', level: 'error', bookId: 'b' }),
  ];
  const seqs = (f: object) => filterEntries(list, 'a', { ...defaultFilters, ...f }).map((e) => e.seq);

  it('filters by Book, level and source; entries without a Book always pass the Book filter', () => {
    expect(seqs({})).toEqual([1, 2]);
    expect(seqs({ allBooks: true })).toEqual([1, 2, 3]);
    expect(seqs({ allBooks: true, problemsOnly: true })).toEqual([2, 3]);
    expect(seqs({ source: 'export' })).toEqual([1]);
  });

  it('reads nothing odd from the browser', () => {
    expect(loadFilters(null)).toEqual(defaultFilters);
    localStorage.setItem('audiobook.studio.console', '{"source":"nope","problemsOnly":1}');
    expect(loadFilters(localStorage)).toEqual(defaultFilters);
    localStorage.setItem('audiobook.studio.console', 'not json');
    expect(loadFilters(localStorage)).toEqual(defaultFilters);
    expect(loadSeen(localStorage)).toEqual({ run: '', books: {} });
  });

  it('remembers what was seen per Book and run', () => {
    let seen = markSeen({ run: '', books: {} }, 'r1', 'a', 5);
    seen = markSeen(seen, 'r1', 'b', 9);
    expect([seenUpTo(seen, 'r1', 'a'), seenUpTo(seen, 'r1', 'b'), seenUpTo(seen, 'r2', 'a')]).toEqual([5, 9, 0]);
    expect(markSeen(seen, 'r1', 'a', 2)).toBe(seen);
    expect(markSeen(seen, 'r2', 'a', 2)).toEqual({ run: 'r2', books: { a: 2 } });
  });

  it('keeps what another tab saw of the same run', () => {
    saveSeen(localStorage, { run: 'r1', books: { a: 5, b: 2 } });
    saveSeen(localStorage, { run: 'r1', books: { b: 9, c: 1 } });
    saveSeen(localStorage, { run: 'r1', books: { b: 3 } });
    expect(loadSeen(localStorage)).toEqual({ run: 'r1', books: { a: 5, b: 9, c: 1 } });
    saveSeen(localStorage, { run: 'r2', books: { a: 1 } });
    expect(loadSeen(localStorage)).toEqual({ run: 'r2', books: { a: 1 } });
    localStorage.setItem('audiobook.studio.console.seen', '{"run":"r2","books":{"a":"x","b":4}}');
    expect(loadSeen(localStorage).books).toEqual({ b: 4 });
    localStorage.setItem('audiobook.studio.console.seen', '{"run":"r2","books":[7]}');
    expect(loadSeen(localStorage).books).toEqual({});
  });

  it('shows an import in every Book, so that its end is seen where its start was', () => {
    const imports = [entry({ seq: 1, kind: 'import-started', source: 'import' }), entry({ seq: 2, kind: 'import-done', source: 'import', bookId: 'new' })];
    expect(filterEntries(imports, 'another', defaultFilters)).toHaveLength(2);
  });

  it('copies an entry of a level and source it does not know, and words what it has', () => {
    const odd = entry({ seq: 1, kind: 'x', level: 'fatal' as never, source: 'moon' as never });
    expect(consoleText(i18n, [odd])).toContain('| Info | moon | x');
    expect(consoleText(i18n, [entry({ seq: 2, kind: 'reflow-undone', count: 1000, skipped: 1000 })])).toContain('1,000 restored, 1,000 skipped');
    expect(consoleText(i18n, [entry({ seq: 3, kind: 'import-cancelled' })])).toContain('Import cancelled.');
  });

  it('writes a row without a Chapter or details on one line', () => {
    expect(consoleText(i18n, [list[1]]).split('\n')).toHaveLength(1);
  });

  it('speaks Vietnamese', () => {
    activateLocale('vi');
    expect(say('export-cancelled')).not.toBe('Export cancelled.');
  });
});
