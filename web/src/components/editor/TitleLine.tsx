import { useEffect, useLayoutEffect, useRef, type Ref, useImperativeHandle } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';

export interface TitleHandle {
  focus: (select?: boolean) => void;
}

interface Props {
  ref: Ref<TitleHandle>;
  value: string;
  readAloud: boolean;
  onChange: (value: string) => void;
  onReadAloud: (on: boolean) => void;
  /** The cursor left the line. */
  onLeave: () => void;
  /** Enter, or ArrowDown at the end of the line: on to the text. */
  onDown: () => void;
  /** The line is the current match of the find row. */
  current?: boolean;
  /** Changes when the current match is to be scrolled to. */
  reveal?: number;
  readOnly?: boolean;
}

/** The first line of the page: the Chapter title, and whether the title is read aloud. */
export function TitleLine({ ref, value, readAloud, onChange, onReadAloud, onLeave, onDown, current = false, reveal = 0, readOnly = false }: Props) {
  const { t } = useLingui();
  const titleOnly = t`Only about the title; to leave the chapter out of narration, set it to Text only or Leave out.`;
  const area = useRef<HTMLTextAreaElement>(null);
  useImperativeHandle(ref, () => ({
    focus: (select) => {
      area.current?.focus();
      if (select) area.current?.select();
    },
  }));
  // A long title takes as many rows as it needs.
  useLayoutEffect(() => {
    const el = area.current;
    if (!el) return;
    const fit = () => {
      el.style.height = 'auto';
      el.style.height = `${el.scrollHeight}px`;
    };
    fit();
    const observer = new ResizeObserver(fit);
    observer.observe(el);
    return () => observer.disconnect();
  }, [value]);
  const shown = useRef(0);
  useEffect(() => {
    if (!current || shown.current === reveal) return;
    shown.current = reveal;
    area.current?.scrollIntoView?.({ block: 'center', behavior: 'smooth' });
  }, [current, reveal]);

  return (
    <div className="flex items-start gap-3 pl-10 pr-10">
      <textarea
        ref={area}
        rows={1}
        aria-label={t`Chapter title`}
        value={value}
        readOnly={readOnly}
        // The title is one line.
        onChange={(e) => onChange(e.target.value.replace(/[\r\n]+/g, ' '))}
        onBlur={onLeave}
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing) return;
          const atEnd = e.currentTarget.selectionStart === value.length;
          if (e.key === 'Enter' || (e.key === 'ArrowDown' && atEnd && !e.altKey && !e.shiftKey)) {
            e.preventDefault();
            onDown();
          }
        }}
        className={`min-w-0 flex-1 resize-none overflow-hidden rounded-lg border border-transparent bg-transparent text-2xl font-semibold leading-snug hover:border-surface-highest focus:border-primary focus:outline-none ${current ? 'ring-2 ring-primary' : ''}`}
      />
      <label title={titleOnly} className="flex min-h-9 shrink-0 cursor-pointer items-center gap-1.5 text-xs text-on-surface-variant">
        <input type="checkbox" role="switch" title={titleOnly} checked={readAloud} disabled={readOnly} onChange={(e) => onReadAloud(e.target.checked)} className="size-4 accent-[var(--color-accent)]" />
        <Trans>Read title aloud</Trans>
      </label>
    </div>
  );
}
