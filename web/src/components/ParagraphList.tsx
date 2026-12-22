import { useEffect, useRef, useState } from 'react';
import { Pencil, Scissors, Trash2 } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { Paragraph } from '../api/books';
import { highlight, paragraphText } from '../lib/chapterSearch';

interface Props {
  paragraphs: Paragraph[];
  onEdit: (index: number, text: string) => void;
  onDelete: (index: number) => void;
  onSplit: (index: number) => void;
  /** The Chapter cannot be split (the Introduction). */
  noSplit?: boolean;
  /** True while a request is running; every action is disabled so a double click cannot repeat it. */
  busy?: boolean;
  /** Pattern whose matches are highlighted in every paragraph. */
  search?: RegExp | null;
  /** Paragraph to scroll to and mark as the current match. */
  activeParagraph?: number | null;
  /** Told whether a paragraph editor is open, and whether it has typed text that is not saved. */
  onEditing?: (open: boolean, typed: boolean) => void;
}

const button = 'flex size-7 items-center justify-center rounded-md hover:bg-surface-highest focus-visible:outline focus-visible:outline-primary disabled:opacity-50';

/** A Chapter's paragraphs as running text. The buttons of a paragraph show on hover and on keyboard focus. */
export function ParagraphList({ paragraphs, onEdit, onDelete, onSplit, noSplit = false, busy = false, search = null, activeParagraph = null, onEditing }: Props) {
  const { t } = useLingui();
  const [editing, setEditing] = useState<number | null>(null);
  const [draft, setDraft] = useState('');
  const open = editing !== null;
  const typed = editing !== null && draft !== paragraphText(paragraphs[editing]);
  useEffect(() => {
    if (!open || !onEditing) return;
    onEditing(true, typed);
    return () => onEditing(false, false);
  }, [open, typed, onEditing]);
  // Indexes shift after a delete or split, so other actions wait until the open editor is closed.
  const locked = busy || editing !== null;
  const activeRef = useRef<HTMLLIElement | null>(null);
  useEffect(() => {
    activeRef.current?.scrollIntoView?.({ block: 'center', behavior: 'smooth' });
  }, [activeParagraph]);

  return (
    <ol className="grid gap-1">
      {paragraphs.map((p, i) => (
        <li
          key={i}
          data-paragraph={i}
          tabIndex={-1} // takes the focus when a change removed the button that had it
          ref={i === activeParagraph ? activeRef : undefined}
          className={`group relative rounded-lg py-1.5 pl-10 pr-24 @min-[912px]:pl-24 ${i === activeParagraph ? 'ring-2 ring-primary' : 'hover:bg-surface-low focus-within:bg-surface-low focus-visible:outline focus-visible:outline-primary'}`}
        >
          {editing === i ? (
            <div data-paragraph-editor className="grid gap-2">
              <textarea
                autoFocus
                value={draft}
                onChange={(e) => setDraft(e.target.value)}
                rows={5}
                aria-label={t`Paragraph text`}
                className="w-full rounded-lg bg-surface-high p-3 leading-relaxed"
              />
              <div className="flex gap-2">
                <button
                  type="button"
                  disabled={busy}
                  className="min-h-9 rounded-lg bg-accent px-4 text-sm font-semibold text-on-primary disabled:opacity-50"
                  onClick={() => {
                    onEdit(i, draft);
                    setEditing(null);
                  }}
                >
                  <Trans>Save</Trans>
                </button>
                <button type="button" className="min-h-9 rounded-lg px-4 text-sm"
                  onClick={(e) => {
                    e.currentTarget.closest('li')?.focus();
                    setEditing(null);
                  }}
                >
                  <Trans>Cancel</Trans>
                </button>
              </div>
            </div>
          ) : (
            <>
              <p className={p.kind === 'heading' ? 'text-lg font-semibold' : 'leading-relaxed'}>
                {highlight(paragraphText(p), search).map((seg, k) =>
                  seg.hit ? (
                    <mark key={k} className="rounded bg-accent/40 text-inherit">
                      {seg.text}
                    </mark>
                  ) : (
                    seg.text
                  )
                )}
              </p>
              {/* One row in the margin: showing it moves no text, and it is no taller than a one-line paragraph, so it never
                  lies over the next one. While it is hidden it takes no clicks. */}
              <div className="pointer-events-none absolute right-1 top-1 flex rounded-md bg-surface-container opacity-0 focus-within:pointer-events-auto focus-within:opacity-100 group-hover:pointer-events-auto group-hover:opacity-100">
                <button
                  type="button"
                  aria-label={t`Edit`}
                  title={t`Edit`}
                  disabled={locked}
                  className={`${button} text-primary`}
                  onClick={() => {
                    setDraft(paragraphText(p));
                    setEditing(i);
                  }}
                >
                  <Pencil aria-hidden="true" className="size-4" />
                </button>
                {i > 0 && !noSplit ? ( // a split at the first paragraph would leave this chapter empty
                  <button type="button" aria-label={t`Start new chapter here`} title={t`Start new chapter here`} disabled={locked} className={button} onClick={() => onSplit(i)}>
                    <Scissors aria-hidden="true" className="size-4" />
                  </button>
                ) : null}
                <button type="button" aria-label={t`Delete`} title={t`Delete`} disabled={locked} className={`${button} text-error`} onClick={() => onDelete(i)}>
                  <Trash2 aria-hidden="true" className="size-4" />
                </button>
              </div>
            </>
          )}
        </li>
      ))}
    </ol>
  );
}
