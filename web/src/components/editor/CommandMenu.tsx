import type { CommandId, CommandItem } from '../../lib/slashCommands';
import { useLayoutEffect, useRef } from 'react';
import { createPortal } from 'react-dom';
import { useLingui } from '@lingui/react/macro';

export interface OpenCommands {
  items: CommandItem[];
  index: number;
  /** Where the cursor is on screen. */
  at: { left: number; top: number; bottom: number };
}

interface Props extends OpenCommands {
  id: string;
  onChoose: (item: CommandItem) => void;
}

export const optionId = (menu: string, id: CommandId) => `${menu}-${id}`;

/** The list under the cursor. The focus stays in the text, which passes the arrows and Enter on. */
export function CommandMenu({ id, items, index, at, onChoose }: Props) {
  const { t } = useLingui();
  const root = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = root.current;
    if (!el) return;
    const margin = 8;
    const below = at.bottom + el.offsetHeight + margin <= window.innerHeight;
    el.style.left = `${Math.max(margin, Math.min(at.left, window.innerWidth - el.offsetWidth - margin))}px`;
    el.style.top = `${Math.max(margin, below ? at.bottom + 4 : at.top - el.offsetHeight - 4)}px`;
  });
  return createPortal(
    <div ref={root} id={id} role="listbox" aria-label={t`Commands`} className="fixed z-50 w-80 rounded-md border border-outline-variant bg-surface-container py-1 shadow-lg">
      {items.map((item, i) => (
        <button
          key={item.id}
          id={optionId(id, item.id)}
          type="button"
          role="option"
          aria-selected={i === index}
          aria-disabled={item.reason ? true : undefined}
          tabIndex={-1}
          // A click must not take the cursor out of the text.
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => !item.reason && onChoose(item)}
          className={`block w-full px-3 py-1.5 text-left text-sm ${i === index ? 'bg-surface-high' : 'hover:bg-surface-high'}`}
        >
          <span className={`flex justify-between gap-2 ${item.reason ? 'opacity-50' : ''}`}>
            <span>{item.label}</span>
            <span className="text-on-surface-variant">/{item.id}</span>
          </span>
          {item.reason ? <span className="block text-xs text-on-surface-variant">{item.reason}</span> : null}
        </button>
      ))}
    </div>,
    document.body
  );
}
