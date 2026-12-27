import { memo, useCallback, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import type { ChapterText } from '../api/library';
import { pieces, type Mark } from '../lib/marks';
import { SENTENCE } from '../lib/textSelection';
import { between, SceneBreak } from './MarkedText';
import { sizeClasses, spacingClasses, type ReaderSettings } from '../hooks/useReaderSettings';

interface Props {
  text: ChapterText;
  activeId: string | null;
  settings: ReaderSettings;
  /** Enter on a Sentence: the menu for the whole of it. Absent where there is no menu. */
  onChoose?: (sentenceId: string) => void;
}

interface SentenceProps {
  id: string;
  text: string;
  marks?: Mark[];
  active: boolean;
  /** The one Sentence the Tab key stops at. */
  stop: boolean;
  /** The last Sentence of its paragraph, after which no line break stands. */
  last: boolean;
  onFocus: (sentenceId: string) => void;
  onKey: (sentenceId: string, e: KeyboardEvent<HTMLElement>) => void;
}

// A Sentence only redraws when something of its own changes, so a long Chapter is not rebuilt every time the audio
// position moves. It is plain text, so that a phone can select across Sentences.
const Sentence = memo(function Sentence({ id, text, marks, active, stop, last, onFocus, onKey }: SentenceProps) {
  const formats = useMemo(() => (marks?.length ? pieces(text, marks) : null), [text, marks]);
  // A line break after the Sentence takes the place of the space before the next one.
  const breaks = !last && formats?.some((p) => p.lineBreak && p.text === '');
  return (
    <span
      id={`s-${id}`}
      data-sentence={id}
      tabIndex={stop ? 0 : -1}
      data-active={active ? 'true' : undefined}
      onFocus={() => onFocus(id)}
      onKeyDown={(e) => onKey(id, e)}
      className={`rounded px-0.5 ${active ? 'bg-accent/30 text-primary' : ''}`}
    >
      {formats ? between(formats, 0, text.length) : text}
      {breaks ? <br /> : ' '}
    </span>
  );
});

/**
 * The Chapter text. The current Sentence is highlighted. A tap does nothing; the text can be selected. One Sentence
 * is a Tab stop, and Left and Right move between Sentences.
 */
export const Reader = memo(function Reader({ text, activeId, settings, onChoose }: Props) {
  const choose = useRef(onChoose);
  choose.current = onChoose;
  const [focused, setFocused] = useState<string | null>(null);
  const onKey = useCallback((id: string, e: KeyboardEvent<HTMLElement>) => {
    if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
    if (e.key === 'Enter') {
      e.preventDefault();
      choose.current?.(id);
    } else if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
      e.preventDefault();
      const all = Array.from(e.currentTarget.closest('article')?.querySelectorAll<HTMLElement>(SENTENCE) ?? []);
      all[all.indexOf(e.currentTarget) + (e.key === 'ArrowLeft' ? -1 : 1)]?.focus();
    }
  }, []);

  const ids = useMemo(() => new Set(text.paragraphs.flatMap((p) => p.sentences.map((s) => s.id))), [text]);
  // Where the keyboard was last, else the Sentence being heard, else the first.
  const stop = [focused, activeId].find((id) => id !== null && ids.has(id)) ?? ids.values().next().value;

  const out: ReactNode[] = [];
  let quoted: ReactNode[] = [];
  // Quoted paragraphs that follow each other are one quote.
  const closeQuote = () => {
    if (quoted.length === 0) return;
    out.push(
      <blockquote key={`q${out.length}`} className="grid gap-[inherit] border-l-[3px] border-outline-variant pl-4">
        {quoted}
      </blockquote>
    );
    quoted = [];
  };
  text.paragraphs.forEach((p, i) => {
    if (p.kind === 'break') {
      closeQuote();
      out.push(<SceneBreak key={i} />);
      return;
    }
    const paragraph = (
      <p key={i} className={p.kind === 'heading' ? 'font-semibold' : ''}>
        {p.sentences.map((s, n) => (
          <Sentence key={s.id} id={s.id} text={s.text} marks={s.marks} active={s.id === activeId} stop={s.id === stop} last={n === p.sentences.length - 1} onFocus={setFocused} onKey={onKey} />
        ))}
      </p>
    );
    if (p.kind === 'quote') quoted.push(paragraph);
    else {
      closeQuote();
      out.push(paragraph);
    }
  });
  closeQuote();

  return (
    <article data-selectable-text className={`grid gap-4 ${sizeClasses[settings.size]} ${spacingClasses[settings.spacing]}`}>
      {out}
    </article>
  );
});
