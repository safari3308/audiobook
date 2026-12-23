import { Fragment, memo, useCallback, useMemo, useRef, type ReactNode } from 'react';
import type { ChapterText } from '../api/library';
import { pieces, type Mark } from '../lib/marks';
import { between, SceneBreak } from './MarkedText';
import { sizeClasses, spacingClasses, type ReaderSettings } from '../hooks/useReaderSettings';

interface Props {
  text: ChapterText;
  activeId: string | null;
  settings: ReaderSettings;
  onSeek: (sentenceId: string) => void;
  /** When set, every word is tappable and calls this instead of seeking. */
  onWord?: (word: string) => void;
}

const WORD = /[\p{L}\p{M}\p{N}]+(?:['’-][\p{L}\p{M}\p{N}]+)*/gu;

/** Splits text into words (tappable) and what lies between them. */
export function tokens(text: string): { word: boolean; text: string }[] {
  const out: { word: boolean; text: string }[] = [];
  let last = 0;
  for (const m of text.matchAll(WORD)) {
    if (m.index > last) out.push({ word: false, text: text.slice(last, m.index) });
    out.push({ word: true, text: m[0] });
    last = m.index + m[0].length;
  }
  if (last < text.length) out.push({ word: false, text: text.slice(last) });
  return out;
}

interface SentenceProps {
  id: string;
  text: string;
  marks?: Mark[];
  active: boolean;
  words: boolean;
  /** The last Sentence of its paragraph, after which no line break stands. */
  last: boolean;
  onSeek: (sentenceId: string) => void;
  onWord: (word: string) => void;
}

// A Sentence only redraws when it becomes or stops being the active one, so a long Chapter does not
// rebuild thousands of word elements every time the audio position moves.
const Sentence = memo(function Sentence({ id, text, marks, active, words, last, onSeek, onWord }: SentenceProps) {
  const parts = useMemo(() => (words ? tokens(text) : null), [words, text]);
  const formats = useMemo(() => (marks?.length ? pieces(text, marks) : null), [text, marks]);
  /** A part of the Sentence's text as it is shown. */
  const shown = (from: number, part: string) => (formats ? between(formats, from, from + part.length) : part);
  // A line break after the Sentence takes the place of the space before the next one.
  const breaks = !last && formats?.some((p) => p.lineBreak && p.text === '')
  let at = 0;
  return (
    <span
      id={`s-${id}`}
      role="button"
      tabIndex={0}
      data-active={active ? 'true' : undefined}
      onClick={() => onSeek(id)}
      onKeyDown={(e) => {
        if (e.target === e.currentTarget && (e.key === 'Enter' || e.key === ' ')) {
          e.preventDefault();
          onSeek(id);
        }
      }}
      className={`cursor-pointer rounded px-0.5 ${active ? 'bg-accent/30 text-primary' : ''}`}
    >
      {parts
        ? parts.map((tok, i) => {
            const from = at;
            at += tok.text.length;
            return tok.word ? (
              <span
                key={i}
                data-word="true"
                role="button"
                tabIndex={0}
                onClick={(e) => {
                  e.stopPropagation();
                  onWord(tok.text);
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault();
                    e.stopPropagation();
                    onWord(tok.text);
                  }
                }}
                className="rounded underline decoration-dotted underline-offset-4"
              >
                {shown(from, tok.text)}
              </span>
            ) : (
              <Fragment key={i}>{shown(from, tok.text)}</Fragment>
            );
          })
        : shown(0, text)}
      {breaks ? <br /> : ' '}
    </span>
  );
});

/** The Chapter text. The current Sentence is highlighted; tapping a Sentence jumps the audio there. */
export function Reader({ text, activeId, settings, onSeek, onWord }: Props) {
  // The page makes new callbacks on every render; Sentences get stable ones that call the latest.
  const seek = useRef(onSeek);
  const word = useRef(onWord);
  seek.current = onSeek;
  word.current = onWord;
  const stableSeek = useCallback((id: string) => seek.current(id), []);
  const stableWord = useCallback((w: string) => word.current?.(w), []);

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
          <Sentence key={s.id} id={s.id} text={s.text} marks={s.marks} active={s.id === activeId} words={Boolean(onWord)} last={n === p.sentences.length - 1} onSeek={stableSeek} onWord={stableWord} />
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

  return <article className={`grid gap-4 ${sizeClasses[settings.size]} ${spacingClasses[settings.spacing]}`}>{out}</article>;
}
