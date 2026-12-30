import { useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import type { AdminBook, AdminStorage } from '../api/admin';
import type { AdminLibrary } from '../hooks/useAdminLibrary';
import { isActive, type AudioMoves } from '../hooks/useAudioMoves';
import type { StorageSettingsController } from '../hooks/useStorageSettings';
import { formatBytes } from '../lib/formatBytes';
import { ConfirmDialog } from './ConfirmDialog';
import { MoveForm } from './MoveForm';
import { MoveList } from './MoveList';
import { RemovalFacts } from './RemovalFacts';
import { StorageBanners } from './StorageBanners';
import { StorageForm } from './StorageForm';

// Hosting and its limits count 1 GB as 10^9 bytes.
const size = (bytes: number) => formatBytes(bytes, 1000);

interface Props extends AdminLibrary {
  moves: AudioMoves;
  settings: StorageSettingsController;
  /** Renders only one Admin section when hosted inside AdminShell's sub-routes. */
  section?: 'all' | 'storages' | 'books' | 'moves';
  /** Called after Audio Moves are started so standalone /admin/books can navigate to /admin/moves. */
  onMoved?: () => void;
}

/** The Storages and the published Books of the Admin page, with Delete: Studio's Unpublish, from Hosting. */
export function LibraryAdmin({
  storages,
  status,
  books,
  unanswered,
  busy,
  failed,
  unpublish,
  retry,
  moves,
  settings,
  section = 'all',
  onMoved,
}: Props) {
  const { t } = useLingui();
  const [picked, setPicked] = useState<string[]>([]);
  const movable = moves.enabled;
  const moving = new Set(moves.moves?.filter(isActive).map((m) => m.book));
  const chosen = books?.filter((b) => b.configured && !moving.has(b.id) && picked.includes(b.id)) ?? [];
  const movesHeading = useRef<HTMLHeadingElement>(null);
  const storagesHeading = useRef<HTMLHeadingElement>(null);
  const [asked, setAsked] = useState<AdminBook | null>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const libraryNotReady = status !== null && status.state !== 'ready';
  const canMutate = status !== null && !status.readOnly;
  const isFirst = (storages?.filter((s) => s.configured).length ?? 0) === 0;
  const showStorages = section === 'all' || section === 'storages';
  const showBooks = section === 'all' || section === 'books';
  const showMoves = section === 'all' || section === 'moves';
  const showAddButton = canMutate && settings.mode === 'closed' && status?.state !== 'none';

  /** The row goes away with its button, so the focus moves to the list's heading. */
  async function remove(book: AdminBook) {
    if (await unpublish(book.id)) heading.current?.focus();
  }

  async function confirmRemoveStorage() {
    if (await settings.confirmRemove()) (storagesHeading.current ?? document.querySelector('main'))?.focus();
  }

  return (
    <>
      {unanswered || moves.unanswered ? (
        <div className="flex flex-wrap items-center gap-2">
          <p role="alert" className="text-sm text-error">
            <Trans>Could not reach the server.</Trans>
          </p>
          <button type="button" onClick={() => {
              void retry();
              void moves.reload();
            }}
            className="min-h-11 rounded-full bg-surface-high px-4 text-sm">
            <Trans>Try again</Trans>
          </button>
        </div>
      ) : null}

      {showStorages ? (
      <section className="grid gap-3">
        {section === 'all' || showAddButton ? (
          <div className="flex flex-wrap items-center justify-between gap-2">
            {section === 'all' ? (
              <h3 ref={storagesHeading} tabIndex={-1} className="font-semibold focus:outline-none">
                <Trans>Storages</Trans>
              </h3>
            ) : null}
            {showAddButton ? (
              <button
                type="button"
                onClick={() => void settings.openAdd()}
                className="min-h-11 rounded-full bg-surface-high px-4 text-sm"
              >
                <Trans>Add Storage</Trans>
              </button>
            ) : null}
          </div>
        ) : null}
        {status ? <StorageBanners status={status} onAddFirst={() => void settings.openAdd()} /> : null}
        {canMutate && settings.kindsError ? (
          <div role="alert" className="flex flex-wrap items-center gap-2 rounded-xl bg-surface-low p-3 text-sm text-error">
            <span>
              <Trans>Could not load available Storage kinds.</Trans>
            </span>
            <button
              type="button"
              onClick={() => void settings.retryKinds()}
              className="min-h-11 rounded-full bg-surface-high px-4 text-sm text-on-surface"
            >
              <Trans>Try again</Trans>
            </button>
          </div>
        ) : null}
        {settings.mode !== 'closed' && settings.draft ? (
          <StorageForm
            mode={settings.mode}
            editing={settings.editing}
            draft={settings.draft}
            kinds={settings.kinds}
            hasMasterKey={status?.hasMasterKey ?? true}
            isFirst={isFirst}
            busy={settings.busy}
            checking={settings.checking}
            checkResult={settings.checkResult}
            error={settings.error}
            onChangeKind={settings.changeKind}
            onUpdateMeta={settings.updateMeta}
            onUpdateField={settings.updateField}
            onUpdateSecret={settings.updateSecret}
            onCheck={() => void settings.runCheck()}
            onSubmit={() => void settings.submit()}
            onCancel={settings.closeForm}
          />
        ) : null}
        {storages === null ? (
          unanswered ? null : (
            <p role="status" className="text-sm text-on-surface-variant">
              <Trans>Loading…</Trans>
            </p>
          )
        ) : storages.length === 0 ? null : (
          <ul className="grid gap-3">
            {storages.map((storage) => (
              <StorageRow
                key={storage.name}
                storage={storage}
                canMutate={canMutate}
                onEdit={() => void settings.openEdit(storage)}
                onRemove={() => settings.askRemove(storage)}
              />
            ))}
          </ul>
        )}
      </section>
      ) : null}

      {showBooks ? (
      <section className="grid gap-3">
        <h3 ref={heading} tabIndex={-1} className="font-semibold">
          <Trans>Published books</Trans>
        </h3>
        {failed ? (
          <p role="alert" className="text-sm text-error">
            {failed === 'moving' ? (
              <Trans>The audio of this book is being moved. Cancel the move, or wait until it is done, then delete.</Trans>
            ) : (
              <Trans>Could not delete the book. Try again.</Trans>
            )}
          </p>
        ) : null}
        {books === null ? (
          unanswered ? null : libraryNotReady ? (
            <p className="rounded-xl bg-surface-low p-4 text-sm text-on-surface-variant">
              <Trans>The Library is not ready yet.</Trans>
            </p>
          ) : (
            <p role="status" className="text-sm text-on-surface-variant">
              <Trans>Loading…</Trans>
            </p>
          )
        ) : books.length === 0 ? (
          <p className="rounded-xl bg-surface-low p-4 text-sm text-on-surface-variant">
            <Trans>No book is published.</Trans>
          </p>
        ) : (
          <ul className="grid gap-3">
            {books.map((book) => {
              const { title, audioStorage } = book;
              const audio = size(book.audioBytes);
              return (
                <li key={book.id} className="grid gap-2 rounded-xl bg-surface-low p-4 text-sm">
                  {movable ? (
                    <label className="flex min-h-11 items-center gap-3">
                      <input
                        type="checkbox"
                        className="size-5 shrink-0 accent-accent"
                        disabled={!book.configured || moving.has(book.id)}
                        checked={chosen.includes(book)}
                        onChange={(e) => setPicked(e.target.checked ? [...picked, book.id] : picked.filter((id) => id !== book.id))}
                      />
                      <span className="min-w-0 break-words font-medium">{title}</span>
                    </label>
                  ) : (
                    <p className="min-w-0 break-words font-medium">{title}</p>
                  )}
                  {moving.has(book.id) ? (
                    <p className="text-on-surface-variant">
                      <Trans>Its audio is being moved.</Trans>
                    </p>
                  ) : null}
                  <p className="break-words text-on-surface-variant">
                    <Trans>
                      Audio: {audio} in {audioStorage}
                    </Trans>
                  </p>
                  {book.configured ? null : (
                    <p className="text-error">
                      <Trans>This storage is not configured. The audio cannot be played.</Trans>
                    </p>
                  )}
                  <button
                    type="button"
                    disabled={busy || moving.has(book.id)}
                    onClick={() => setAsked(book)}
                    aria-label={t`Delete ${title}`}
                    className="min-h-11 justify-self-start rounded-full bg-surface-high px-5 text-error disabled:opacity-50"
                  >
                    <Trans>Delete</Trans>
                  </button>
                </li>
              );
            })}
          </ul>
        )}
        {movable && storages && books && books.length > 0 ? (
          <MoveForm
            books={chosen}
            storages={storages}
            starting={moves.starting}
            refused={moves.refused}
            titles={books}
            onMove={async (to) => {
              const ids = chosen.map((b) => b.id);
              setPicked([]);
              const refusals = await moves.start(ids, to);
              if (onMoved) {
                if (refusals.length === 0) onMoved();
              } else {
                movesHeading.current?.focus();
              }
            }}
          />
        ) : null}
      </section>
      ) : null}

      {showMoves ? (
        section === 'moves' && storages === null ? (
          unanswered ? null : (
            <p role="status" className="text-sm text-on-surface-variant">
              <Trans>Loading…</Trans>
            </p>
          )
        ) : movable ? (
          section === 'moves' && moves.moves === null ? (
            moves.unanswered ? null : (
              <p role="status" className="text-sm text-on-surface-variant">
                <Trans>Loading…</Trans>
              </p>
            )
          ) : (
            <MoveList {...moves} storages={storages ?? []} heading={movesHeading} />
          )
        ) : section === 'moves' ? (
          <div className="grid gap-3 rounded-xl bg-surface-low p-5 text-sm">
            <p className="font-medium">
              <Trans>Audio Moves need at least two configured Storages.</Trans>
            </p>
            <p className="text-on-surface-variant">
              <Trans>Add another Storage to move published Books' audio between Storages without interrupting Listeners.</Trans>
            </p>
            <Link
              to="/admin/storages"
              className="inline-flex min-h-11 items-center justify-self-start rounded-full bg-surface-high px-5 font-medium text-on-surface"
            >
              <Trans>Go to Storages</Trans>
            </Link>
          </div>
        ) : null
      ) : null}

      {showBooks && asked ? (
        <ConfirmDialog
          title={t`Delete this book?`}
          confirmLabel={t`Delete`}
          onCancel={() => setAsked(null)}
          onConfirm={() => {
            const book = asked;
            setAsked(null);
            void remove(book);
          }}
        >
          <RemovalFacts title={asked.title} frees={asked.frees} />
        </ConfirmDialog>
      ) : null}

      {showStorages && settings.takeOverPrompt ? (
        <ConfirmDialog
          title={t`Use this existing Library?`}
          confirmLabel={t`Take over Library`}
          busy={settings.busy}
          onCancel={settings.cancelTakeOver}
          onConfirm={() => void settings.confirmTakeOver()}
        >
          <Trans>
            This Storage already holds a Library with {settings.takeOverPrompt.existing.bookCount} book(s). Take it over and serve those books here?
          </Trans>
        </ConfirmDialog>
      ) : null}

      {showStorages && settings.removeTarget ? (
        <ConfirmDialog
          title={t`Remove this Storage?`}
          confirmLabel={t`Remove`}
          busy={settings.busy}
          onCancel={settings.cancelRemove}
          onConfirm={() => void confirmRemoveStorage()}
          detail={
            settings.removeError ? (
              <div role="alert" className="mt-3 grid gap-1 text-sm text-error">
                {settings.removeError.kind === 'in_use' && settings.removeError.reasons?.length ? (
                  <>
                    <p>
                      <Trans>This Storage cannot be removed yet:</Trans>
                    </p>
                    <ul className="list-disc pl-5">
                      {settings.removeError.reasons.map((r) => (
                        <li key={r}>{r}</li>
                      ))}
                    </ul>
                  </>
                ) : (
                  <p>{settings.removeError.message || <Trans>Could not remove the Storage. Try again.</Trans>}</p>
                )}
              </div>
            ) : null
          }
        >
          <Trans>
            Remove "{settings.removeTarget.label}" from Hosting settings? No files in the Storage are deleted.
          </Trans>
        </ConfirmDialog>
      ) : null}
    </>
  );
}

function StorageStateBadge({ state }: { state: string }) {
  switch (state) {
    case 'ready':
      return (
        <span className="rounded-full bg-surface-highest px-2 py-0.5 text-xs text-on-surface">
          <Trans>Ready</Trans>
        </span>
      );
    case 'locked':
      return (
        <span className="rounded-full bg-surface-highest px-2 py-0.5 text-xs text-error">
          <Trans>Locked</Trans>
        </span>
      );
    case 'unreachable':
      return (
        <span className="rounded-full bg-surface-highest px-2 py-0.5 text-xs text-error">
          <Trans>Unreachable</Trans>
        </span>
      );
    case 'starting':
      return (
        <span className="rounded-full bg-surface-highest px-2 py-0.5 text-xs text-on-surface-variant">
          <Trans>Starting</Trans>
        </span>
      );
    case 'unconfigured':
      return (
        <span className="rounded-full bg-surface-highest px-2 py-0.5 text-xs text-error">
          <Trans>Not configured</Trans>
        </span>
      );
    default:
      return null;
  }
}

function StorageRow({
  storage,
  canMutate,
  onEdit,
  onRemove,
}: {
  storage: AdminStorage;
  canMutate: boolean;
  onEdit: () => void;
  onRemove: () => void;
}) {
  const { t, i18n } = useLingui();
  const { label, usedBytes, limitBytes, freeBytes } = storage;
  const used = size(usedBytes ?? 0);
  const limit = size(limitBytes);
  const free = freeBytes !== undefined && freeBytes !== null ? size(freeBytes) : null;
  const freeing = size(storage.freeingBytes);
  // A screen reader hears that freeing has started and ended, not each size in between.
  const old = size(storage.retiringBytes ?? 0);
  const due = storage.retiringUntil ? new Date(storage.retiringUntil).toLocaleString(i18n.locale, { dateStyle: 'medium', timeStyle: 'short' }) : '';
  const running = storage.freeingBytes > 0 && storage.configured && storage.reachable;
  const [started, setStarted] = useState(false);
  if (running && !started) setStarted(true);
  return (
    <li className="grid gap-1 rounded-xl bg-surface-low p-4 text-sm">
      <p className="flex flex-wrap items-center gap-2">
        <span className="min-w-0 break-words font-medium">{label}</span>
        {storage.kind ? (
          <span className="rounded-full bg-surface-high px-2 py-0.5 text-xs text-on-surface-variant">{storage.kind}</span>
        ) : null}
        {storage.main ? (
          <span className="rounded-full bg-surface-highest px-2 py-0.5 text-xs">
            <Trans>Main storage</Trans>
          </span>
        ) : null}
        {storage.state ? <StorageStateBadge state={storage.state} /> : null}
      </p>
      {!storage.configured ? (
        <p className="text-error">
          <Trans>Not configured.</Trans>
        </p>
      ) : storage.state === 'locked' ? (
        <p className="text-error">
          <Trans>Locked. Enter its secrets again to unlock it.</Trans>
        </p>
      ) : !storage.reachable ? (
        <p className="text-error">
          <Trans>It cannot be reached or used right now.</Trans>
        </p>
      ) : !storage.counted ? null : (
        <p className="text-on-surface-variant">
          {usedBytes === null ? (
            <Trans>Used space is not known yet.</Trans>
          ) : limitBytes > 0 ? (
            <Trans>
              {used} of {limit} used
            </Trans>
          ) : (
            <Trans>{used} used, no limit</Trans>
          )}
        </p>
      )}
      {free !== null ? (
        <p className="text-on-surface-variant">
          <Trans>{free} free on disk</Trans>
        </p>
      ) : null}
      {storage.takesAudio === false ? (
        <p className="text-xs text-on-surface-variant">
          <Trans>Does not take new audio.</Trans>
        </p>
      ) : null}
      {storage.freeingBytes > 0 ? (
        <p className="text-on-surface-variant">
          {!storage.configured ? (
            <Trans>{freeing} of deleted books will be freed when this storage is configured again.</Trans>
          ) : !storage.reachable ? (
            <Trans>{freeing} of deleted books will be freed when this storage can be used again.</Trans>
          ) : (
            <Trans>{freeing} of deleted books is being freed.</Trans>
          )}
        </p>
      ) : null}
      {storage.retiringBytes > 0 ? (
        <p className="text-on-surface-variant">
          {storage.configured ? (
            <Trans>
              {old} of old audio of moved books will be deleted. The last of it is due on {due}.
            </Trans>
          ) : (
            <Trans>{old} of old audio of moved books stays there until this storage is configured again.</Trans>
          )}
        </p>
      ) : null}
      {canMutate && storage.configured ? (
        <div className="mt-2 flex flex-wrap gap-2">
          <button
            type="button"
            onClick={onEdit}
            aria-label={t`Edit ${label}`}
            className="min-h-11 rounded-full bg-surface-high px-4 text-sm"
          >
            <Trans>Edit</Trans>
          </button>
          <button
            type="button"
            onClick={onRemove}
            aria-label={t`Remove ${label}`}
            className="min-h-11 rounded-full bg-surface-high px-4 text-sm text-error"
          >
            <Trans>Remove</Trans>
          </button>
        </div>
      ) : null}
      <p role="status" className="sr-only">
        {!started ? null : running ? (
          <Trans>Freeing the space of deleted books in {label}.</Trans>
        ) : storage.freeingBytes === 0 ? (
          <Trans>The space of deleted books in {label} has been freed.</Trans>
        ) : null}
      </p>
    </li>
  );
}
