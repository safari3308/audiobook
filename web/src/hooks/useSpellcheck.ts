import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  spellcheckApi,
  type ApplySpellAllResult,
  type BookSpellSummary,
  type SpellIssue,
} from '../api/spellcheck';
import {
  buildSpellReplacements,
  filterSpellIssues,
  groupIssuesByChapter,
  replaceChapterIssues,
  withoutDictWord,
  type SpellFilter,
  type SpellJumpTarget,
} from '../lib/spellcheck';

export const SPELLCHECK_DEBOUNCE_MS = 450;

export interface SpellcheckOptions {
  bookId: string;
  language: 'en' | 'vi';
  chapters: ReadonlyArray<{ id: string; title: string }>;
  onApplied?: (chapterId: string, result: ApplySpellAllResult) => void;
}

/**
 * Manages book-wide and chapter-level Spell Check state, session ignores,
 * Book/Studio custom dictionaries, `allowEnglish`, and jump coordination.
 */
export function useSpellcheck({ bookId, language, chapters, onApplied }: SpellcheckOptions) {
  const [summary, setSummary] = useState<BookSpellSummary | null>(null);
  const [issues, setIssues] = useState<SpellIssue[]>([]);
  const [scanning, setScanning] = useState(false);
  const [error, setError] = useState('');
  const [includeExcluded, setIncludeExcluded] = useState(false);
  const [filter, setFilter] = useState<SpellFilter>('all');
  const [ignored, setIgnored] = useState<Set<string>>(() => new Set());
  const [allowEnglish, setAllowEnglishState] = useState(true);
  const [bookWords, setBookWords] = useState<string[]>([]);
  const [studioWords, setStudioWords] = useState<string[]>([]);
  const [dictLoaded, setDictLoaded] = useState(false);
  const [dictVersion, setDictVersion] = useState(0);
  const [applying, setApplying] = useState(false);
  const [jumpTarget, setJumpTarget] = useState<SpellJumpTarget | null>(null);

  const scanAbort = useRef<AbortController | null>(null);
  const jumpNonce = useRef(0);
  const mounted = useRef(true);
  const issuesRef = useRef(issues);
  useEffect(() => {
    issuesRef.current = issues;
  }, [issues]);
  const onAppliedRef = useRef(onApplied);
  useEffect(() => {
    onAppliedRef.current = onApplied;
  });

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      scanAbort.current?.abort();
    };
  }, []);

  const loadDictionaries = useCallback(async () => {
    try {
      const [bd, sd] = await Promise.all([
        spellcheckApi.getBookDictionary(bookId),
        spellcheckApi.getStudioDictionary(),
      ]);
      if (!mounted.current) return;
      setAllowEnglishState(bd.allowEnglish);
      setBookWords(bd.words);
      setStudioWords(sd);
      setDictLoaded(true);
    } catch {
      // Dictionary fetch failure is non-fatal until user interacts with dictionary controls.
    }
  }, [bookId]);

  const scanBook = useCallback(
    async (opts?: { includeExcluded?: boolean }) => {
      const inc = opts?.includeExcluded ?? includeExcluded;
      scanAbort.current?.abort();
      const ctrl = new AbortController();
      scanAbort.current = ctrl;
      setScanning(true);
      setError('');
      try {
        const res = await spellcheckApi.checkBook(bookId, { includeExcluded: inc }, ctrl.signal);
        if (!mounted.current || ctrl.signal.aborted) return;
        setSummary(res);
        setIssues(res.issues);
        setAllowEnglishState(res.allowEnglish);
        setIgnored(new Set());
        if (!dictLoaded) void loadDictionaries();
      } catch (err) {
        if (err instanceof DOMException && err.name === 'AbortError') return;
        if (!mounted.current) return;
        setError(err instanceof Error ? err.message : String(err));
      } finally {
        if (mounted.current && scanAbort.current === ctrl) setScanning(false);
      }
    },
    [bookId, includeExcluded, dictLoaded, loadDictionaries]
  );

  const ignoreIssue = useCallback((issue: SpellIssue) => {
    setIgnored((prev) => {
      if (prev.has(issue.id)) return prev;
      const next = new Set(prev);
      next.add(issue.id);
      return next;
    });
  }, []);

  const removeIssueById = useCallback((id: string) => {
    setIssues((prev) => prev.filter((issue) => issue.id !== id));
  }, []);

  const setChapterIssues = useCallback((chapterId: string, next: SpellIssue[]) => {
    setIssues((prev) => replaceChapterIssues(prev, chapterId, next));
  }, []);

  const addBookWord = useCallback(
    async (word: string) => {
      setError('');
      try {
        const bd = await spellcheckApi.updateBookDictionary(bookId, { word });
        if (!mounted.current) return;
        setAllowEnglishState(bd.allowEnglish);
        setBookWords(bd.words);
        setIssues((prev) => withoutDictWord(prev, word));
        setDictVersion((n) => n + 1);
      } catch (err) {
        if (mounted.current) setError(err instanceof Error ? err.message : String(err));
      }
    },
    [bookId]
  );

  const removeBookWord = useCallback(
    async (word: string) => {
      setError('');
      try {
        const bd = await spellcheckApi.removeBookDictionaryWord(bookId, word);
        if (!mounted.current) return;
        setAllowEnglishState(bd.allowEnglish);
        setBookWords(bd.words);
        setDictVersion((n) => n + 1);
      } catch (err) {
        if (mounted.current) setError(err instanceof Error ? err.message : String(err));
      }
    },
    [bookId]
  );

  const addStudioWord = useCallback(async (word: string) => {
    setError('');
    try {
      const words = await spellcheckApi.addStudioDictionaryWord(word);
      if (!mounted.current) return;
      setStudioWords(words);
      setIssues((prev) => withoutDictWord(prev, word));
      setDictVersion((n) => n + 1);
    } catch (err) {
      if (mounted.current) setError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  const removeStudioWord = useCallback(async (word: string) => {
    setError('');
    try {
      const words = await spellcheckApi.removeStudioDictionaryWord(word);
      if (!mounted.current) return;
      setStudioWords(words);
      setDictVersion((n) => n + 1);
    } catch (err) {
      if (mounted.current) setError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  const setAllowEnglish = useCallback(
    async (allow: boolean): Promise<boolean> => {
      setError('');
      try {
        const bd = await spellcheckApi.updateBookDictionary(bookId, { allowEnglish: allow });
        if (!mounted.current) return false;
        setAllowEnglishState(bd.allowEnglish);
        setBookWords(bd.words);
        setDictVersion((n) => n + 1);
        return true;
      } catch (err) {
        if (mounted.current) setError(err instanceof Error ? err.message : String(err));
        return false;
      }
    },
    [bookId]
  );

  const applyChapterAll = useCallback(
    async (
      chapterId: string,
      base: string,
      chapterIssues: readonly SpellIssue[],
      opts?: { partial?: boolean }
    ): Promise<ApplySpellAllResult | null> => {
      const replacements = buildSpellReplacements(chapterIssues);
      if (replacements.length === 0) return null;
      const appliedIds = new Set(
        chapterIssues.filter((i) => i.suggestions[0] && i.suggestions[0] !== i.original).map((i) => i.id)
      );
      const hasOtherIssues = issuesRef.current.some((i) => i.chapterId === chapterId && !appliedIds.has(i.id));
      const needsRecheck = Boolean(opts?.partial) || replacements.length < chapterIssues.length || hasOtherIssues;
      setApplying(true);
      setError('');
      try {
        const result = await spellcheckApi.applyAll(bookId, chapterId, base, replacements);
        if (!mounted.current) return result;
        if (needsRecheck) {
          // Re-check the updated Chapter so unfixable, filtered-out, or remaining issues stay visible with fresh UTF-16 offsets.
          try {
            const checked = await spellcheckApi.checkChapter(bookId, chapterId);
            if (mounted.current) {
              setIssues((prev) => replaceChapterIssues(prev, chapterId, checked.issues));
            }
          } catch {
            if (mounted.current) {
              setIssues((prev) => prev.filter((i) => !appliedIds.has(i.id)));
            }
          }
        } else {
          setIssues((prev) => prev.filter((i) => i.chapterId !== chapterId));
        }
        onAppliedRef.current?.(chapterId, result);
        return result;
      } catch (err) {
        if (mounted.current) setError(err instanceof Error ? err.message : String(err));
        return null;
      } finally {
        if (mounted.current) setApplying(false);
      }
    },
    [bookId]
  );

  const requestJump = useCallback((issue: SpellIssue) => {
    jumpNonce.current += 1;
    setJumpTarget({
      chapterId: issue.chapterId,
      paragraphIndex: issue.paragraphIndex,
      start: issue.start,
      end: issue.end,
      original: issue.original,
      issueId: issue.id,
      nonce: jumpNonce.current,
    });
  }, []);

  const clearJumpTarget = useCallback(() => setJumpTarget(null), []);

  const visibleIssues = useMemo(
    () => filterSpellIssues(issues, filter, ignored),
    [issues, filter, ignored]
  );

  const allActiveIssues = useMemo(
    () => filterSpellIssues(issues, 'all', ignored),
    [issues, ignored]
  );

  const groups = useMemo(
    () => groupIssuesByChapter(visibleIssues, chapters),
    [visibleIssues, chapters]
  );

  return {
    language,
    summary,
    issues,
    visibleIssues,
    totalCount: allActiveIssues.length,
    groups,
    scanning,
    applying,
    error,
    setError,
    includeExcluded,
    setIncludeExcluded,
    filter,
    setFilter,
    ignored,
    allowEnglish,
    bookWords,
    studioWords,
    dictLoaded,
    dictVersion,
    jumpTarget,
    loadDictionaries,
    scanBook,
    ignoreIssue,
    removeIssueById,
    setChapterIssues,
    addBookWord,
    removeBookWord,
    addStudioWord,
    removeStudioWord,
    setAllowEnglish,
    applyChapterAll,
    requestJump,
    clearJumpTarget,
  };
}
