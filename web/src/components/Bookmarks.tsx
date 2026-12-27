import { useState } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import { Bookmark as BookmarkIcon } from 'lucide-react';
import type { Bookmark } from '../api/bookmarks';
import type { PublishedManifest } from '../api/library';
import { useBookmarkRows } from '../hooks/useBookmarkRows';
import { BookmarkList } from './BookmarkList';
import { Sheet } from './Sheet';

interface Props {
  manifest: PublishedManifest;
  bookmarks: Bookmark[];
  /** Only the sign on the button, where room is short. */
  compact?: boolean;
  onAdd: (bookmark: Bookmark) => void;
  onRemove: (bookmark: Bookmark) => void;
  onOpen: (bookmark: Bookmark) => void;
  onListen: (bookmark: Bookmark) => void;
}

/** The button "Bookmarks" and the list it opens. */
export function Bookmarks({ manifest, bookmarks, compact, onAdd, onRemove, onOpen, onListen }: Props) {
  const { t } = useLingui();
  const [open, setOpen] = useState(false);
  const { rows, keep, forget } = useBookmarkRows(manifest, bookmarks);
  const close = () => {
    setOpen(false);
    forget();
  };
  return (
    <>
      <button
        type="button"
        aria-haspopup="dialog"
        aria-label={compact ? t`Bookmarks` : undefined}
        onClick={() => setOpen(true)}
        className={`flex min-h-11 shrink-0 items-center gap-2 rounded-full text-sm ${compact ? 'min-w-11 justify-center' : 'justify-self-start bg-surface-high px-4'}`}
      >
        <BookmarkIcon size={18} aria-hidden />
        {compact ? null : <Trans>Bookmarks</Trans>}
      </button>
      {open ? (
        <Sheet label={t`Bookmarks`} closeLabel={t`Close the bookmarks`} onClose={close}>
          <p className="text-lg font-semibold">
            <Trans>Bookmarks</Trans>
          </p>
          <BookmarkList
            rows={rows}
            onOpen={(b) => {
              close();
              onOpen(b);
            }}
            onListen={(b) => {
              // Before the sheet goes: this is still the tap that lets audio start.
              onListen(b);
              close();
            }}
            onRemove={(b) => {
              keep(b);
              onRemove(b);
            }}
            onUndo={onAdd}
          />
        </Sheet>
      ) : null}
    </>
  );
}
