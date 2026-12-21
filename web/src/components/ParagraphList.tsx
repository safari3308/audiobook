import { useEffect, useRef, useState } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { Paragraph } from '../api/books';
import { highlight, paragraphText } from '../lib/chapterSearch';

interface Props {
  paragraphs: Paragraph[];
  onEdit: (index: number, text: string) => void;
  onDelete: (index: number) => void;
  onSplit: (index: number) => void;
  /** True while a request is running; every action is disabled so a double click cannot repeat it. */
  busy?: boolean;
  /** Pattern whose matches are highlighted in every card. */
  search?: RegExp | null;
  /** Paragraph to scroll to and mark as the current match. */
  activeParagraph?: number | null;
}

/** Not on the first paragraph (empty head); on the last one only for a heading, which stays as the new chapter's body. */
const canSplit = (paragraphs: Paragraph[], i: number) =>
  i > 0 && (i < paragraphs.length - 1 || paragraphs[i].kind === 'heading');

export function ParagraphList({ paragraphs, onEdit, onDelete, onSplit, busy = false, search = null, activeParagraph = null }: Props) {
  const { t } = useLingui();
  const [editing, setEditing] = useState<number | null>(null);
  const [draft, setDraft] = useState('');
  // Indexes shift after a delete or split, so other actions wait until the open editor is closed.
  const locked = busy || editing !== null;
  const activeRef = useRef<HTMLLIElement | null>(null);
  useEffect(() => {
    activeRef.current?.scrollIntoView?.({ block: 'center', behavior: 'smooth' });
  }, [activeParagraph]);

  return (
    <ol className="grid gap-3">
      {paragraphs.map((p, i) => (
        <li
          key={i}
          ref={i === activeParagraph ? activeRef : undefined}
          className={`rounded-xl bg-surface-low p-3 ${i === activeParagraph ? 'ring-2 ring-primary' : ''}`}
        >
          {editing === i ? (
            <div className="grid gap-2">
              <textarea
                value={draft}
                onChange={(e) => setDraft(e.target.value)}
                rows={5}
                aria-label={t`Paragraph text`}
                className="w-full rounded-xl bg-surface-high p-3"
              />
              <div className="flex gap-2">
                <button
                  type="button"
                  disabled={busy}
                  className="min-h-11 rounded-full bg-accent px-4 text-sm font-semibold text-on-primary disabled:opacity-50"
                  onClick={() => {
                    onEdit(i, draft);
                    setEditing(null);
                  }}
                >
                  <Trans>Save</Trans>
                </button>
                <button type="button" className="min-h-11 rounded-full px-4 text-sm" onClick={() => setEditing(null)}>
                  <Trans>Cancel</Trans>
                </button>
              </div>
            </div>
          ) : (
            <>
              <p className={p.kind === 'heading' ? 'text-lg font-semibold' : 'leading-relaxed'}>{highlight(paragraphText(p), search).map((seg, k) =>
                  seg.hit ? (
                    <mark key={k} className="rounded bg-accent/40 text-inherit">
                      {seg.text}
                    </mark>
                  ) : (
                    seg.text
                  ),
                )}
              </p>
              <div className="mt-2 flex flex-wrap gap-2 text-sm">
                <button
                  type="button"
                  disabled={locked}
                  className="min-h-11 rounded-full px-3 text-primary disabled:opacity-50"
                  onClick={() => {
                    setDraft(paragraphText(p));
                    setEditing(i);
                  }}
                >
                  <Trans>Edit</Trans>
                </button>
                <button type="button" disabled={locked} className="min-h-11 rounded-full px-3 text-error disabled:opacity-50" onClick={() => onDelete(i)}>
                  <Trans>Delete</Trans>
                </button>
                {canSplit(paragraphs, i) ? (
                  <button type="button" disabled={locked} className="min-h-11 rounded-full px-3 disabled:opacity-50" onClick={() => onSplit(i)}>
                    <Trans>Start new chapter here</Trans>
                  </button>
                ) : null}
              </div>
            </>
          )}
        </li>
      ))}
    </ol>
  );
}
