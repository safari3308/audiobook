import { useCallback, useEffect, useRef, type ReactNode, type RefObject } from 'react';
import { useLingui } from '@lingui/react/macro';
import { useTouchClicks } from '../hooks/useTouchClicks';

export interface SelectionEntry {
  id: string;
  label: ReactNode;
  onChoose: () => void;
}

interface Props {
  entries: SelectionEntry[];
  /** While the selection changes the menu is not seen and lets touches through, so a handle can cross it. */
  hidden: boolean;
  /** Takes the focus each time this changes to another number than 0: one for every choice by keyboard. */
  focus: number;
  /** Where it stands. */
  className: string;
  menu: RefObject<HTMLDivElement | null>;
}

/** What can be done with the selected text. It stands at a fixed place at the bottom, not beside the selection. */
export function SelectionMenu({ entries, hidden, focus, className, menu }: Props) {
  const { t } = useLingui();
  const first = useRef<HTMLButtonElement>(null);
  const touchClicks = useTouchClicks();
  // One ref for as long as the menu stands: a new one in the middle of a touch would lose it.
  const root = useCallback(
    (element: HTMLDivElement | null) => {
      menu.current = element;
      const undo = touchClicks(element);
      // With a cleanup React does not call the ref with null, so it is emptied here.
      return () => {
        menu.current = null;
        undo?.();
      };
    },
    [menu, touchClicks]
  );
  useEffect(() => {
    if (focus) first.current?.focus({ preventScroll: true });
  }, [focus]);
  return (
    <div
      ref={root}
      role="toolbar"
      aria-label={t`Selected text`}
      data-over-text
      // A press must not take the selection away.
      onMouseDown={(e) => e.preventDefault()}
      className={`flex select-none justify-center gap-2 px-4 pb-2 ${hidden ? 'invisible' : ''} ${className}`}
    >
      {entries.map((entry, i) => (
        <button
          key={entry.id}
          ref={i === 0 ? first : undefined}
          type="button"
          onClick={entry.onChoose}
          className="pointer-events-auto min-h-12 min-w-0 flex-1 rounded-full bg-accent px-2 py-1 text-sm leading-tight font-semibold text-on-primary shadow-lg"
        >
          {entry.label}
        </button>
      ))}
    </div>
  );
}
