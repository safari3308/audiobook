import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { compileSearch, findMatches, rememberFind, rememberedFind } from '../lib/chapterSearch';
import { hasShortcutModifier } from '../lib/platform';

/** `select()` alone does not move the focus in every browser. */
function focusAndSelect(input: HTMLInputElement | null) {
  input?.focus();
  input?.select();
}

/**
 * The find row of the Chapter page: the pattern (remembered per Book while the app is open), its matches and
 * the current one. Cmd/Ctrl+F opens it while focus is in the Chapter column; elsewhere the browser's own find
 * keeps the key. A closed row highlights nothing.
 */
export function useChapterFind(bookId: string, texts: string[], enabled = true, debounceMs = 0) {
  const [find, setFind] = useState(() => rememberedFind(bookId));
  const [debouncedPattern, setDebouncedPattern] = useState(() => find.pattern);
  const [step, setStep] = useState(0);
  /** Changes when the author steps or changes the pattern: then, and only then, the match is scrolled to. */
  const [reveal, setReveal] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const wantFocus = useRef(false);
  const { pattern, open } = find;
  const pending = open && debounceMs > 0 && pattern !== '' && debouncedPattern !== pattern;
  const activePattern = !open ? '' : debounceMs > 0 && pattern !== '' ? debouncedPattern : pattern;
  const search = useMemo(() => compileSearch(activePattern), [activePattern]);
  const matches = useMemo(() => findMatches(texts, search.re), [texts, search]);
  const current = matches.length ? ((step % matches.length) + matches.length) % matches.length : -1;

  useEffect(() => {
    if (!open || debounceMs <= 0) {
      if (debouncedPattern !== pattern) setDebouncedPattern(pattern);
      return;
    }
    if (pattern === '' || debouncedPattern === pattern) return;
    const timer = window.setTimeout(() => {
      setDebouncedPattern(pattern);
      setStep(0);
      setReveal((n) => n + 1);
    }, debounceMs);
    return () => window.clearTimeout(timer);
  }, [open, pattern, debounceMs, debouncedPattern]);

  useEffect(() => rememberFind(bookId, find), [bookId, find]);
  useEffect(() => {
    if (open && wantFocus.current) focusAndSelect(input.current);
    wantFocus.current = false;
  }, [open]);

  const show = useCallback(() => {
    setReveal((n) => n + 1);
    wantFocus.current = true;
    focusAndSelect(input.current); // already open: just go there
    setFind((f) => ({ ...f, open: true }));
  }, []);
  const close = useCallback(() => {
    setDebouncedPattern((prev) => (prev === pattern ? prev : pattern));
    setFind((f) => ({ ...f, open: false }));
    button.current?.focus();
  }, [pattern]);
  const setPattern = useCallback(
    (value: string) => {
      setFind((f) => ({ ...f, pattern: value }));
      if (value === '' || debounceMs <= 0) {
        setDebouncedPattern(value);
        setStep(0);
        setReveal((n) => n + 1);
      }
    },
    [debounceMs]
  );

  const stepTo = useCallback(
    (delta: 1 | -1) => {
      if (pending) {
        setDebouncedPattern(pattern);
        setStep(0);
        setReveal((n) => n + 1);
        return;
      }
      setStep(current < 0 ? 0 : current + delta);
      setReveal((n) => n + 1);
    },
    [pending, pattern, current]
  );

  useEffect(() => {
    if (!enabled) return; // the browser's own find keeps the key
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.isComposing || e.key.toLowerCase() !== 'f' || !hasShortcutModifier(e)) return;
      if (!(e.target as HTMLElement | null)?.closest?.('[data-chapter-column]') || document.querySelector('[aria-modal="true"], [role="menu"]')) return;
      e.preventDefault();
      show();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [show, enabled]);

  return {
    open,
    pattern,
    pending,
    re: search.re,
    error: search.error,
    matches,
    current,
    /** Paragraph index of the current match. */
    active: current >= 0 ? matches[current] : null,
    input,
    button,
    show,
    close,
    setPattern,
    step: stepTo,
    reveal,
  };
}
