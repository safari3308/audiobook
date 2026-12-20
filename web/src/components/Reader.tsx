import { memo, useCallback, useMemo, useRef } from 'react';
import type { ChapterText } from '../api/library';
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
  active: boolean;
  words: boolean;
  onSeek: (sentenceId: string) => void;
  onWord: (word: string) => void;
}

// A Sentence only redraws when it becomes or stops being the active one, so a long Chapter does not
// rebuild thousands of word elements every time the audio position moves.
const Sentence = memo(function Sentence({ id, text, active, words, onSeek, onWord }: SentenceProps) {
  const parts = useMemo(() => (words ? tokens(text) : null), [words, text]);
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
        ? parts.map((tok, i) =>
            tok.word ? (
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
                {tok.text}
              </span>
            ) : (
              tok.text
            )
          )
        : text}{' '}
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

  return (
    <article className={`grid gap-4 ${sizeClasses[settings.size]} ${spacingClasses[settings.spacing]}`}>
      {text.paragraphs.map((p, i) => (
        <p key={i} className={p.kind === 'heading' ? 'font-semibold' : ''}>
          {p.sentences.map((s) => (
            <Sentence
              key={s.id}
              id={s.id}
              text={s.text}
              active={s.id === activeId}
              words={Boolean(onWord)}
              onSeek={stableSeek}
              onWord={stableWord}
            />
          ))}
        </p>
      ))}
    </article>
  );
}
