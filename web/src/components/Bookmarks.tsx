import { useState } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import { Bookmark as BookmarkIcon } from 'lucide-react';
import type { Bookmark } from '../api/bookmarks';
import type { PublishedManifest } from '../api/library';
import type { Kept } from '../lib/bookmarks';
import { useBookmarkRows } from '../hooks/useBookmarkRows';
import { BookmarkList } from './BookmarkList';
import { Sheet } from './Sheet';

interface Props {
  manifest: PublishedManifest;
  bookmarks: Bookmark[];
  /** Only the sign on the button, where room is short. */
  compact?: boolean;
  /** What became of the last change, or nothing. */
  status: string;
  /** The same when it did not go well: the list itself shows what did. */
  problem: string;
  /** Something else stands where that is shown; it is only heard. */
  quiet?: boolean;
  onAdd: (bookmark: Bookmark) => Kept;
  onRemove: (bookmark: Bookmark) => Kept;
  onOpen: (bookmark: Bookmark) => void;
  onListen: (bookmark: Bookmark) => void;
}

const pill = 'rounded-full bg-surface-highest px-4 py-2 text-sm shadow-lg';

/** The button "Bookmarks", the list it opens, and the word about the last change. */
export function Bookmarks({ manifest, bookmarks, compact, status, problem, quiet, onAdd, onRemove, onOpen, onListen }: Props) {
  const { t } = useLingui();
  const [open, setOpen] = useState(false);
  const { rows, keep, restore, forget } = useBookmarkRows(manifest, bookmarks);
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
              if (onRemove(b) === 'kept') keep(b);
            }}
            onUndo={(b) => {
              if (onAdd(b) === 'kept') restore(b);
            }}
          />
          {/* In the sheet: what is outside a modal one is not heard. */}
          <div aria-live="polite" className="sticky bottom-0 flex justify-center">
            {problem ? <p className={pill}>{problem}</p> : null}
          </div>
        </Sheet>
      ) : null}
      {/* Always there, so that a screen reader hears what is put in it. It holds nothing to press. */}
      <div aria-live="polite" className="pointer-events-none fixed inset-x-0 bottom-(--bottom-visible,0px) z-20 flex justify-center px-4 pb-2">
        {status && !open ? <p className={quiet ? 'sr-only' : pill}>{status}</p> : null}
      </div>
    </>
  );
}
