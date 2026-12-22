import type { Editor } from '@tiptap/core';
import { TextSelection } from '@tiptap/pm/state';
import { Bold, Italic, TextQuote } from 'lucide-react';
import { useLingui } from '@lingui/react/macro';

export type Format = 'bold' | 'italic' | 'quote';

/** The bar over a selection: which formats all of it has, and where it stands in the editor's box. */
export interface Bar {
  bold: boolean;
  italic: boolean;
  quote: boolean;
  /** The selection is in headings only, which hold plain text. */
  plain: boolean;
  left: number;
  top: number;
}

const HEIGHT = 40;
const WIDTH = 128;

/** The top of the area that the page scrolls in, above which nothing shows. */
function visibleTop(from: HTMLElement) {
  for (let el = from.parentElement; el; el = el.parentElement) {
    if (/auto|scroll/.test(getComputedStyle(el).overflowY)) return el.getBoundingClientRect().top;
  }
  return 0;
}

/** The bar for the present selection, or null when no words are selected. */
export function barAt(editor: Editor, box: HTMLElement | null): Bar | null {
  const { state, view } = editor;
  const { selection, doc, schema } = state;
  if (!box || !editor.isEditable || selection.empty || !(selection instanceof TextSelection)) return null;
  const { from, to } = selection;
  let words = false;
  let quote = true;
  let plain = true;
  const has = { bold: true, italic: true };
  doc.nodesBetween(from, to, (node) => {
    if (node.isTextblock) {
      quote &&= node.type.name === 'blockquote';
      plain &&= node.type.name === 'heading';
      return node.type.name !== 'heading';
    }
    if (node.isText) {
      words = true;
      has.bold &&= Boolean(schema.marks.bold.isInSet(node.marks));
      has.italic &&= Boolean(schema.marks.italic.isInSet(node.marks));
    }
    return true;
  });
  if (!words && !plain) return null;
  // Where the screen cannot say (a test without layout), the bar stands at the top.
  let left = 0;
  let top = 0;
  try {
    const first = view.coordsAtPos(from);
    const outer = box.getBoundingClientRect();
    // Above the first selected line; below the last one when there is no room, so no selected line is covered.
    const above = first.top - HEIGHT;
    top = (above >= visibleTop(box) ? above : view.coordsAtPos(to).bottom + 4) - outer.top;
    left = Math.max(0, Math.min(first.left - outer.left, outer.width - WIDTH));
  } catch {
    // no layout
  }
  return { bold: words && has.bold, italic: words && has.italic, quote, plain, left, top };
}

const button = 'inline-flex size-9 items-center justify-center rounded-md hover:bg-surface-high aria-pressed:bg-primary aria-pressed:text-on-primary aria-disabled:opacity-40';

export function FormatBar({ bold, italic, quote, plain, left, top, onToggle, onClose }: Bar & { onToggle: (format: Format) => void; onClose: () => void }) {
  const { t } = useLingui();
  const items = [
    { format: 'bold' as const, label: t`Bold`, on: bold, off: plain, Icon: Bold },
    { format: 'italic' as const, label: t`Italic`, on: italic, off: plain, Icon: Italic },
    { format: 'quote' as const, label: t`Quote`, on: quote, off: false, Icon: TextQuote },
  ];
  return (
    <div
      role="toolbar"
      aria-label={t`Formatting`}
      onKeyDown={(e) => {
        if (e.key !== 'Escape') return;
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }}
      // A click must not take the selection out of the text.
      onMouseDown={(e) => e.preventDefault()}
      className="absolute z-20 flex gap-1 rounded-md border border-outline-variant bg-surface-container p-0.5 shadow-lg"
      style={{ left, top }}
    >
      {items.map(({ format, label, on, off, Icon }) => (
        <button key={format} type="button" aria-label={label} title={label} aria-pressed={on} aria-disabled={off || undefined} onClick={() => !off && onToggle(format)} className={button}>
          <Icon aria-hidden="true" className="size-4" />
        </button>
      ))}
    </div>
  );
}
