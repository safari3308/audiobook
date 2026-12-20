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

/** The Chapter text. The current Sentence is highlighted; tapping a Sentence jumps the audio there. */
export function Reader({ text, activeId, settings, onSeek, onWord }: Props) {
  return (
    <article className={`grid gap-4 ${sizeClasses[settings.size]} ${spacingClasses[settings.spacing]}`}>
      {text.paragraphs.map((p, i) => (
        <p key={i} className={p.kind === 'heading' ? 'font-semibold' : ''}>
          {p.sentences.map((s) => (
            <span
              key={s.id}
              id={`s-${s.id}`}
              role="button"
              tabIndex={0}
              data-active={s.id === activeId ? 'true' : undefined}
              onClick={() => onSeek(s.id)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  onSeek(s.id);
                }
              }}
              className={`cursor-pointer rounded px-0.5 ${s.id === activeId ? 'bg-accent/30 text-primary' : ''}`}
            >
              {onWord
                ? tokens(s.text).map((tok, i) =>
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
                : s.text}
              {' '}
            </span>
          ))}
        </p>
      ))}
    </article>
  );
}
