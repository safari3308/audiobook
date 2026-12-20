import type { ChapterText } from '../api/library';
import { sizeClasses, spacingClasses, type ReaderSettings } from '../hooks/useReaderSettings';

interface Props {
  text: ChapterText;
  activeId: string | null;
  settings: ReaderSettings;
  onSeek: (sentenceId: string) => void;
}

/** The Chapter text. The current Sentence is highlighted; tapping a Sentence jumps the audio there. */
export function Reader({ text, activeId, settings, onSeek }: Props) {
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
              {s.text}{' '}
            </span>
          ))}
        </p>
      ))}
    </article>
  );
}
