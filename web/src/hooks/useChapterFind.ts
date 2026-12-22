import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { Paragraph } from '../api/books';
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
export function useChapterFind(bookId: string, paragraphs: Paragraph[] | null) {
  const [find, setFind] = useState(() => rememberedFind(bookId));
  const [step, setStep] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const wantFocus = useRef(false);
  const { pattern, open } = find;
  const search = useMemo(() => compileSearch(open ? pattern : ''), [open, pattern]);
  const matches = useMemo(() => (paragraphs ? findMatches(paragraphs, search.re) : []), [paragraphs, search]);
  const current = matches.length ? ((step % matches.length) + matches.length) % matches.length : -1;

  useEffect(() => rememberFind(bookId, find), [bookId, find]);
  useEffect(() => {
    if (open && wantFocus.current) focusAndSelect(input.current);
    wantFocus.current = false;
  }, [open]);

  const show = useCallback(() => {
    wantFocus.current = true;
    focusAndSelect(input.current); // already open: just go there
    setFind((f) => ({ ...f, open: true }));
  }, []);
  const close = useCallback(() => {
    setFind((f) => ({ ...f, open: false }));
    button.current?.focus();
  }, []);
  const setPattern = useCallback((value: string) => {
    setFind((f) => ({ ...f, pattern: value }));
    setStep(0);
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.isComposing || e.key.toLowerCase() !== 'f' || !hasShortcutModifier(e)) return;
      if (!(e.target as HTMLElement | null)?.closest?.('[data-chapter-column]') || document.querySelector('[aria-modal="true"], [role="menu"]')) return;
      e.preventDefault();
      show();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [show]);

  return {
    open,
    pattern,
    re: search.re,
    error: search.error,
    matches,
    current,
    /** Paragraph index of the current match. */
    active: current >= 0 ? matches[current] : null,
    /** Paragraphs a split can start at: the first one never counts. */
    cuts: useMemo(() => matches.filter((i) => i > 0), [matches]),
    input,
    button,
    show,
    close,
    setPattern,
    step: (delta: 1 | -1) => setStep(current < 0 ? 0 : current + delta),
  };
}
