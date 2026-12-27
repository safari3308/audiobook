import { useCallback, useEffect, useRef, useState, type RefObject } from 'react';
import { selectedText, SENTENCE, type SelectedText } from '../lib/textSelection';

/** The menu stays away while the selection changes, until it has rested this long. */
export const SETTLE_MS = 350;
/** iOS drops a short selection between the finger coming down on the menu and the click. */
export const GONE_MS = 400;
export const SCROLL_REST_MS = 400;
/** A handle closer than this to the menu swallows the taps near it. */
const HANDLE_REACH = 70;
/** Where such a handle is scrolled to, above the menu: room for the phone's own menu too. */
const HANDLE_CLEAR = 84;

const droppers = new Set<() => void>();

/** Drops the selection in the text, for what opens over it. */
export function dropSelection() {
  droppers.forEach((drop) => drop());
}

const same = (a: SelectedText | null, b: SelectedText) =>
  a !== null && a.sentenceId === b.sentenceId && a.start === b.start && a.text === b.text;

interface Options {
  /** What holds the text. */
  text: RefObject<HTMLElement | null>;
  menu: RefObject<HTMLElement | null>;
  /** What scrolls the text, when that is not the page. */
  scroller?: RefObject<HTMLElement | null>;
  /** Nothing but the text can be selected while this page is open, so that a handle cannot leave it. */
  confine?: boolean;
}

export interface TextSelectionState {
  /** What the menu acts on. It is kept while the browser's own selection goes away under a tap. */
  selected: SelectedText | null;
  /** A handle may be moving. */
  changing: boolean;
  /** Counts the choices made with `choose`, so the focus goes to the menu for each; 0 for a selection by hand. */
  keyboardChoice: number;
  /** Selects a whole Sentence, for the keyboard. */
  choose: (sentenceId: string) => void;
  drop: () => void;
}

/** The selection in the Chapter text. It redraws its user only when what is selected changes. */
export function useTextSelection({ text, menu, scroller, confine = false }: Options): TextSelectionState {
  const [selected, setSelected] = useState<SelectedText | null>(null);
  const [changing, setChanging] = useState(false);
  const [keyboardChoice, setKeyboardChoice] = useState(0);
  const choices = useRef(0);
  const kept = useRef<SelectedText | null>(null);
  const keyboard = useRef(false);
  const commands = useRef<{ choose: (id: string) => void; drop: () => void }>({ choose: () => {}, drop: () => {} });

  useEffect(() => {
    let settle: ReturnType<typeof setTimeout> | undefined;
    let gone: ReturnType<typeof setTimeout> | undefined;
    let rest: ReturnType<typeof setTimeout> | undefined;
    let bounds: readonly unknown[] = [];
    /** A finger or the mouse is down on the menu. */
    let held = false;
    let mouse = false;
    /** The Sentence the keyboard came from, to go back to. */
    let from: HTMLElement | null = null;

    const read = () => {
      const selection = window.getSelection();
      if (!selection || selection.rangeCount === 0 || selection.isCollapsed || !text.current) return null;
      const range = selection.getRangeAt(0);
      const found = selectedText(range, text.current);
      return found && { found, range };
    };

    const clear = () => {
      clearTimeout(settle);
      settle = undefined;
      clearTimeout(gone);
      clearTimeout(rest);
      gone = undefined;
      bounds = [];
      from = null;
      kept.current = null;
      keyboard.current = false;
      setSelected(null);
      setChanging(false);
      setKeyboardChoice(0);
    };

    // A handle hidden under the menu swallows the taps near it: the text scrolls until it stands above.
    const free = () => {
      const now = read();
      const bar = menu.current?.getBoundingClientRect();
      // Neither the mouse nor the keyboard has handles. A menu without a height is not there.
      if (mouse || keyboard.current || !now || !bar || bar.bottom <= bar.top) return;
      const lines = now.range.getClientRects();
      for (const line of [lines[lines.length - 1], lines[0]]) {
        if (line && line.bottom > bar.top - HANDLE_REACH && line.top < window.innerHeight) {
          (scroller?.current ?? window).scrollBy({ top: line.bottom - bar.top + HANDLE_CLEAR });
          return;
        }
      }
    };

    const later = () => {
      clearTimeout(gone);
      gone = setTimeout(() => {
        gone = undefined;
        if (!held && !read()) clear();
      }, GONE_MS);
    };

    const onSelection = () => {
      const now = read();
      if (!now) {
        // Dropped before it rested: the menu must not show on its way out. Should the same selection come back,
        // it rests anew.
        if (settle !== undefined && !keyboard.current) {
          clearTimeout(settle);
          settle = undefined;
          bounds = [];
        }
        if (kept.current && !keyboard.current && gone === undefined) later();
        return;
      }
      clearTimeout(gone);
      gone = undefined;
      const { found, range } = now;
      const next = [range.startContainer, range.startOffset, range.endContainer, range.endOffset];
      // The browser may move the ends of what `choose` selected to other nodes.
      const unchanged = same(kept.current, found) && (keyboard.current || next.every((v, i) => v === bounds[i]));
      bounds = next;
      if (unchanged) return;
      keyboard.current = false;
      setKeyboardChoice(0);
      if (!same(kept.current, found)) {
        kept.current = found;
        setSelected(found);
      }
      setChanging(true);
      clearTimeout(settle);
      settle = setTimeout(() => {
        settle = undefined;
        setChanging(false);
        free();
      }, SETTLE_MS);
    };

    const onScroll = () => {
      if (!kept.current) return;
      clearTimeout(rest);
      rest = setTimeout(free, SCROLL_REST_MS);
    };

    const drop = () => {
      const back = menu.current?.contains(document.activeElement) ? from : null;
      if (kept.current) window.getSelection()?.removeAllRanges();
      clear();
      back?.focus({ preventScroll: true });
    };

    const onDown = (e: PointerEvent) => {
      mouse = e.pointerType === 'mouse';
      held = Boolean(menu.current?.contains(e.target as Node));
      // A selection made with the keyboard stays when the browser drops it, but not when something else is pressed.
      if (!held && keyboard.current) {
        window.getSelection()?.removeAllRanges();
        clear();
      }
    };
    const onUp = () => {
      if (!held) return;
      held = false;
      // After the click that follows.
      if (kept.current && !keyboard.current && !read()) later();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && kept.current && !e.defaultPrevented) {
        e.preventDefault();
        drop();
      }
    };

    const choose = (sentenceId: string) => {
      const sentence = Array.from(text.current?.querySelectorAll<HTMLElement>(SENTENCE) ?? []).find((s) => s.dataset.sentence === sentenceId);
      if (!sentence || !text.current) return;
      const range = document.createRange();
      range.selectNodeContents(sentence);
      const found = selectedText(range, text.current);
      if (!found) return;
      clear();
      from = sentence;
      kept.current = found;
      keyboard.current = true;
      // Only to show which Sentence the menu is for.
      window.getSelection()?.removeAllRanges();
      window.getSelection()?.addRange(range);
      setSelected(found);
      setKeyboardChoice(++choices.current);
    };

    commands.current = { choose, drop };
    droppers.add(drop);
    document.addEventListener('selectionchange', onSelection);
    document.addEventListener('scroll', onScroll, { passive: true, capture: true });
    document.addEventListener('pointerdown', onDown, true);
    document.addEventListener('pointerup', onUp, true);
    document.addEventListener('pointercancel', onUp, true);
    window.addEventListener('keydown', onKey);
    return () => {
      droppers.delete(drop);
      document.removeEventListener('selectionchange', onSelection);
      document.removeEventListener('scroll', onScroll, { capture: true });
      document.removeEventListener('pointerdown', onDown, true);
      document.removeEventListener('pointerup', onUp, true);
      document.removeEventListener('pointercancel', onUp, true);
      window.removeEventListener('keydown', onKey);
      clearTimeout(settle);
      clearTimeout(gone);
      clearTimeout(rest);
    };
  }, [text, menu, scroller]);

  // What the styles and the touch rule go by.
  const has = selected !== null;
  useEffect(() => {
    if (!has) return;
    const root = document.documentElement;
    root.dataset.selecting = changing ? 'changing' : 'resting';
    return () => {
      delete root.dataset.selecting;
    };
  }, [has, changing]);
  useEffect(() => {
    if (!confine) return;
    const root = document.documentElement;
    root.dataset.confineSelection = '';
    return () => {
      delete root.dataset.confineSelection;
    };
  }, [confine]);

  const choose = useCallback((id: string) => commands.current.choose(id), []);
  const drop = useCallback(() => commands.current.drop(), []);
  return { selected, changing, keyboardChoice, choose, drop };
}
