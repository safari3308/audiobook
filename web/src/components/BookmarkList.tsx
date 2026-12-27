import { useId, useState } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import { Trash2 } from 'lucide-react';
import type { Bookmark } from '../api/bookmarks';
import type { BookmarkRow } from '../hooks/useBookmarkRows';

interface Props {
  rows: BookmarkRow[];
  onOpen: (bookmark: Bookmark) => void;
  onListen: (bookmark: Bookmark) => void;
  onRemove: (bookmark: Bookmark) => void;
  onUndo: (bookmark: Bookmark) => void;
}

const action = 'min-h-12 rounded-full bg-surface-high px-4 text-sm';

/** The Bookmarks of one Book, in its order. */
export function BookmarkList({ rows, onOpen, onListen, onRemove, onUndo }: Props) {
  const { t, i18n } = useLingui();
  const ids = useId();
  // The entry that was just taken back, which gets the focus its Undo button had.
  const [back, setBack] = useState<string | null>(null);
  if (rows.length === 0) {
    return (
      <p className="text-sm text-on-surface-variant">
        <Trans>No bookmarks yet. Select words in a chapter and choose "Bookmark".</Trans>
      </p>
    );
  }
  return (
    <ol className="grid gap-2">
      {rows.map(({ id, bookmark, chapter, removed }, n) => {
        const words = `${ids}${n}`;
        const date = new Date(bookmark.createdAt).toLocaleDateString(i18n.locale);
        const content = (
          <>
            <span className="text-xs font-semibold text-primary">{chapter ? chapter.title : <Trans>Chapter not found</Trans>}</span>
            <span id={words} className="leading-snug">
              {bookmark.text}
            </span>
            <span className="text-xs text-on-surface-variant">{date}</span>
          </>
        );
        return (
          <li key={id} className="grid gap-2 rounded-xl bg-surface-low p-3">
            {removed ? (
              <div className="flex items-center justify-between gap-3">
                <span role="status" className="text-sm text-on-surface-variant">
                  <Trans>Bookmark removed</Trans>
                </span>
                {/* The button that had the focus is gone with the entry. */}
                <button type="button" autoFocus onClick={() => {
                    setBack(id);
                    onUndo(bookmark);
                  }} aria-describedby={words} className={action}>
                  <Trans>Undo</Trans>
                </button>
                <span id={words} className="sr-only">
                  {bookmark.text}
                </span>
              </div>
            ) : (
              <>
                {chapter ? (
                  <button type="button" onClick={() => onOpen(bookmark)} className="grid min-h-11 gap-1 text-left">
                    {content}
                  </button>
                ) : (
                  <div className="grid gap-1">{content}</div>
                )}
                <div className="flex items-center justify-end gap-2">
                  {chapter && chapter.parts.length > 0 ? (
                    <button type="button" onClick={() => onListen(bookmark)} aria-describedby={words} className={action}>
                      <Trans>Listen from here</Trans>
                    </button>
                  ) : null}
                  <button type="button" autoFocus={id === back} onClick={() => onRemove(bookmark)} aria-label={t`Remove bookmark`} aria-describedby={words} className="flex size-12 items-center justify-center rounded-full bg-surface-high">
                    <Trash2 size={18} aria-hidden />
                  </button>
                </div>
              </>
            )}
          </li>
        );
      })}
    </ol>
  );
}
