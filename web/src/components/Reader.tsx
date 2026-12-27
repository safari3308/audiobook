import { memo, useCallback, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import type { ChapterText } from '../api/library';
import { Trans, useLingui } from '@lingui/react/macro';
import { Bookmark } from 'lucide-react';
import { pieces, type Mark } from '../lib/marks';
import { SENTENCE } from '../lib/textSelection';
import { between, SceneBreak } from './MarkedText';
import { sizeClasses, spacingClasses, type ReaderSettings } from '../hooks/useReaderSettings';

interface Props {
  text: ChapterText;
  activeId: string | null;
  settings: ReaderSettings;
  /** The Sentences in which a Bookmark starts. */
  marked?: ReadonlySet<string>;
  /** Enter on a Sentence: the menu for the whole of it. Absent where there is no menu. */
  onChoose?: (sentenceId: string) => void;
}

interface SentenceProps {
  id: string;
  text: string;
  marks?: Mark[];
  active: boolean;
  /** Set when a Bookmark starts here: the name of the sign. */
  mark?: string;
  /** The one Sentence the Tab key stops at. */
  stop: boolean;
  /** A button that a screen reader can press, while the Listener has asked for that. */
  button: boolean;
  onPress: (sentenceId: string) => void;
  /** The last Sentence of its paragraph, after which no line break stands. */
  last: boolean;
  onFocus: (sentenceId: string) => void;
  onKey: (sentenceId: string, e: KeyboardEvent<HTMLElement>) => void;
}

// A Sentence only redraws when something of its own changes, so a long Chapter is not rebuilt every time the audio
// position moves. It is plain text, so that a phone can select across Sentences.
const Sentence = memo(function Sentence({ id, text, marks, active, mark, stop, button, last, onFocus, onKey, onPress }: SentenceProps) {
  const formats = useMemo(() => (marks?.length ? pieces(text, marks) : null), [text, marks]);
  // A line break after the Sentence takes the place of the space before the next one.
  const breaks = !last && formats?.some((p) => p.lineBreak && p.text === '');
  return (
    <span
      id={`s-${id}`}
      data-sentence={id}
      role={button ? 'button' : undefined}
      tabIndex={stop ? 0 : -1}
      onClick={button ? () => onPress(id) : undefined}
      data-active={active ? 'true' : undefined}
      onFocus={() => onFocus(id)}
      onKeyDown={(e) => onKey(id, e)}
      className={`rounded px-0.5 ${active ? 'bg-accent/30 text-primary' : ''}`}
    >
      {/* A drawing without text nodes, so that positions in the Sentence stay as they are. */}
      {mark ? <Bookmark role="img" aria-label={mark} className="mr-0.5 inline size-3.5 select-none fill-current align-baseline text-primary" /> : null}
      {formats ? between(formats, 0, text.length) : text}
      {breaks ? <br /> : ' '}
    </span>
  );
});

/**
 * The Chapter text. The current Sentence is highlighted. A tap does nothing; the text can be selected. One Sentence
 * is a Tab stop, and Left and Right move between Sentences.
 */
export const Reader = memo(function Reader({ text, activeId, settings, marked, onChoose }: Props) {
  const { t } = useLingui();
  const sign = t`Bookmarked`;
  const choose = useRef(onChoose);
  choose.current = onChoose;
  const [focused, setFocused] = useState<string | null>(null);
  // Screen readers activate with a click, which a Sentence must not take from an ordinary tap.
  const [buttons, setButtons] = useState(false);
  const onPress = useCallback((id: string) => choose.current?.(id), []);
  const onKey = useCallback((id: string, e: KeyboardEvent<HTMLElement>) => {
    if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
    if (e.key === 'Enter' || (e.key === ' ' && e.currentTarget.getAttribute('role') === 'button')) {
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
          <Sentence key={s.id} id={s.id} text={s.text} marks={s.marks} active={s.id === activeId} mark={marked?.has(s.id) ? sign : undefined} stop={s.id === stop} button={buttons && Boolean(onChoose)} onPress={onPress} last={n === p.sentences.length - 1} onFocus={setFocused} onKey={onKey} />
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
    <>
      {onChoose ? (
        // Seen only with the keyboard's focus on it, so no tap on a phone's screen reaches it.
        <button
          type="button"
          aria-pressed={buttons}
          onClick={() => setButtons((on) => !on)}
          className="sr-only focus:not-sr-only focus:mb-3 focus:min-h-11 focus:rounded focus:border focus:border-outline focus:px-3 focus:text-sm"
        >
          <Trans>Sentences as buttons</Trans>
        </button>
      ) : null}
      <article data-selectable-text className={`grid gap-4 ${sizeClasses[settings.size]} ${spacingClasses[settings.spacing]}`}>
        {out}
      </article>
    </>
  );
});
