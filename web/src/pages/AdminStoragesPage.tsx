import { useState } from 'react';
import { Plus } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { AdminStorage } from '../api/admin';
import { useAdminContext } from '../components/adminContext';
import { AdminLoadError } from '../components/AdminLoadError';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { ProgressBar } from '../components/ProgressBar';
import { StorageBanners } from '../components/StorageBanners';
import { StorageDrawer } from '../components/StorageDrawer';
import { StorageForm } from '../components/StorageForm';
import { formatBytes } from '../lib/formatBytes';

// Hosting and its limits count 1 GB as 10^9 bytes.
const size = (bytes: number) => formatBytes(bytes, 1000);

/** Hosting Admin Storages page (`/admin/storages`, spec 040 FR-9). */
export function AdminStoragesPage() {
  const { t } = useLingui();
  const { library, settings } = useAdminContext();

  const { storages, status, unanswered, retry } = library;
  const canMutate = status !== null && !status.readOnly;
  const configuredCount = storages?.filter((s) => s.configured).length ?? 0;
  const isFirst = configuredCount === 0;
  const showAddButton = canMutate && status?.state !== 'none';

  async function confirmRemoveStorage() {
    if (await settings.confirmRemove()) {
      document.querySelector('main')?.focus();
    }
  }

  const drawerTitle =
    settings.mode === 'add' ? (
      isFirst ? (
        <Trans>Add first Storage</Trans>
      ) : (
        <Trans>Add Storage</Trans>
      )
    ) : (
      <Trans>Edit Storage</Trans>
    );

  return (
    <section className="grid gap-4">
      {unanswered ? <AdminLoadError onRetry={() => void retry()} /> : null}

      {showAddButton ? (
        <div className="flex flex-wrap items-center justify-end gap-2">
          <button
            type="button"
            onClick={() => void settings.openAdd()}
            className="inline-flex min-h-11 items-center gap-2 rounded-full bg-accent px-5 text-sm font-semibold text-on-primary hover:opacity-90"
          >
            <Plus size={18} aria-hidden="true" />
            <Trans>Add Storage</Trans>
          </button>
        </div>
      ) : null}

      {status ? <StorageBanners status={status} onAddFirst={() => void settings.openAdd()} /> : null}

      {canMutate && settings.kindsError ? (
        <div role="alert" className="flex flex-wrap items-center gap-3 rounded-xl bg-surface-low p-3 text-sm text-error">
          <span>
            <Trans>Could not load available Storage kinds.</Trans>
          </span>
          <button
            type="button"
            onClick={() => void settings.retryKinds()}
            className="min-h-11 rounded-full bg-surface-high px-4 text-sm font-medium text-on-surface"
          >
            <Trans>Try again</Trans>
          </button>
        </div>
      ) : null}

      {storages === null ? (
        unanswered ? null : (
          <p role="status" className="text-sm text-on-surface-variant">
            <Trans>Loading…</Trans>
          </p>
        )
      ) : storages.length === 0 ? null : (
        <ul className="grid gap-4 lg:grid-cols-2">
          {storages.map((storage) => (
            <StorageCard
              key={storage.name}
              storage={storage}
              canMutate={canMutate}
              onEdit={() => void settings.openEdit(storage)}
              onRemove={() => settings.askRemove(storage)}
            />
          ))}
        </ul>
      )}

      {settings.mode !== 'closed' && settings.draft ? (
        <StorageDrawer title={drawerTitle} busy={settings.busy} onClose={settings.closeForm}>
          <StorageForm
            hideHeading
            labelledBy="storage-drawer-title"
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
        </StorageDrawer>
      ) : null}

      {settings.takeOverPrompt ? (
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

      {settings.removeTarget ? (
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
    </section>
  );
}

function StorageKindBadge({ kind }: { kind: string }) {
  const lower = kind.toLowerCase();
  return (
    <span className="rounded-full bg-surface-high px-2.5 py-0.5 text-xs font-medium text-on-surface-variant">
      {lower === 's3' ? 'S3' : lower === 'folder' ? <Trans>Folder</Trans> : kind}
    </span>
  );
}

function StorageStatePill({ state }: { state: string }) {
  switch (state) {
    case 'ready':
      return (
        <span className="rounded-full bg-surface-highest px-2.5 py-0.5 text-xs font-medium text-on-surface">
          <Trans>Ready</Trans>
        </span>
      );
    case 'locked':
      return (
        <span className="rounded-full bg-surface-highest px-2.5 py-0.5 text-xs font-medium text-error">
          <Trans>Locked</Trans>
        </span>
      );
    case 'unreachable':
      return (
        <span className="rounded-full bg-surface-highest px-2.5 py-0.5 text-xs font-medium text-error">
          <Trans>Unreachable</Trans>
        </span>
      );
    case 'starting':
      return (
        <span className="rounded-full bg-surface-highest px-2.5 py-0.5 text-xs font-medium text-on-surface-variant">
          <Trans>Starting</Trans>
        </span>
      );
    case 'unconfigured':
      return (
        <span className="rounded-full bg-surface-highest px-2.5 py-0.5 text-xs font-medium text-error">
          <Trans>Not configured</Trans>
        </span>
      );
    default:
      return null;
  }
}

function StorageCard({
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
  const old = size(storage.retiringBytes ?? 0);
  const due = storage.retiringUntil
    ? new Date(storage.retiringUntil).toLocaleString(i18n.locale, { dateStyle: 'medium', timeStyle: 'short' })
    : '';
  const running = storage.freeingBytes > 0 && storage.configured && storage.reachable;
  const [started, setStarted] = useState(false);
  if (running && !started) setStarted(true);

  const showUsageBar = storage.configured && storage.reachable && storage.counted && usedBytes !== null && limitBytes > 0;

  return (
    <li className="flex flex-col gap-3 rounded-2xl border border-surface-high bg-surface-low p-5 text-sm">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <h4 className="min-w-0 break-words text-base font-semibold text-on-surface">{label}</h4>
          {storage.main ? (
            <span className="rounded-full bg-accent/20 px-2.5 py-0.5 text-xs font-semibold text-primary">
              <Trans>Main Storage</Trans>
            </span>
          ) : null}
          {storage.kind ? <StorageKindBadge kind={storage.kind} /> : null}
        </div>
        {storage.state ? <StorageStatePill state={storage.state} /> : null}
      </div>

      <div className="grid gap-1.5">
        {!storage.configured ? (
          <p className="text-error">
            <Trans>Not configured.</Trans>
          </p>
        ) : storage.state === 'locked' ? (
          <p className="text-error">
            <Trans>Locked. Enter its secrets again to unlock it.</Trans>
          </p>
        ) : storage.state === 'starting' ? (
          <p className="text-on-surface-variant">
            <Trans>Connecting to this Storage…</Trans>
          </p>
        ) : !storage.reachable ? (
          <p className="text-error">
            <Trans>It cannot be reached or used right now.</Trans>
          </p>
        ) : !storage.counted ? null : (
          <p className="tabular-nums text-on-surface-variant">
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

        {showUsageBar ? (
          <ProgressBar
            value={Math.min(usedBytes, limitBytes)}
            max={limitBytes}
            label={t`Storage usage of ${label}`}
            className="h-2 w-full"
          />
        ) : null}

        {free !== null ? (
          <p className="tabular-nums text-on-surface-variant">
            <Trans>{free} free on disk</Trans>
          </p>
        ) : null}
      </div>

      <div className="grid gap-1 text-xs text-on-surface-variant">
        {storage.configured ? (
          <p>
            {storage.takesAudio === false ? (
              <Trans>Does not take new audio.</Trans>
            ) : (
              <Trans>Takes audio</Trans>
            )}
          </p>
        ) : null}

        {storage.freeingBytes > 0 ? (
          <p className="tabular-nums">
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
          <p className="tabular-nums">
            {storage.configured ? (
              <Trans>
                {old} of old audio of moved books will be deleted. The last of it is due on {due}.
              </Trans>
            ) : (
              <Trans>{old} of old audio of moved books stays there until this storage is configured again.</Trans>
            )}
          </p>
        ) : null}
      </div>

      {canMutate && storage.configured ? (
        <div className="mt-auto flex flex-wrap gap-2 pt-1">
          <button
            type="button"
            onClick={onEdit}
            aria-label={t`Edit ${label}`}
            className="min-h-11 rounded-full bg-surface-high px-4 text-sm font-medium text-on-surface hover:bg-surface-highest"
          >
            <Trans>Edit</Trans>
          </button>
          <button
            type="button"
            onClick={onRemove}
            aria-label={t`Remove ${label}`}
            className="min-h-11 rounded-full bg-surface-high px-4 text-sm font-medium text-error hover:bg-surface-highest"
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
