import { Trans } from '@lingui/react/macro';
import type { StorageSettingsStatus } from '../api/admin';

interface Props {
  status: StorageSettingsStatus;
  onAddFirst: () => void;
}

/** Status banners for Storage configuration: env migration, master key notices, and non-ready states. */
export function StorageBanners({ status, onAddFirst }: Props) {
  const removable = status.removableEnvVars ?? [];

  return (
    <div className="grid gap-3">
      {status.state === 'none' ? (
        <div role="status" className="grid gap-3 rounded-xl bg-surface-low p-4 text-sm">
          <p className="font-medium">
            <Trans>No Storage is set up yet.</Trans>
          </p>
          <p className="text-on-surface-variant">
            <Trans>Add the first Storage to start the Library. It becomes the Main Storage and holds book text, covers and metadata.</Trans>
          </p>
          {status.readOnly ? null : (
            <button
              type="button"
              onClick={onAddFirst}
              className="min-h-11 justify-self-start rounded-full bg-accent px-5 text-sm font-semibold text-on-primary"
            >
              <Trans>Add first Storage</Trans>
            </button>
          )}
        </div>
      ) : null}

      {status.state === 'locked' ? (
        <p role="alert" className="rounded-xl bg-surface-low p-4 text-sm text-error">
          <Trans>The Main Storage is locked. Enter its secrets again to unlock it. No book is lost.</Trans>
        </p>
      ) : null}

      {status.state === 'unreachable' ? (
        <p role="alert" className="rounded-xl bg-surface-low p-4 text-sm text-error">
          <Trans>The Main Storage cannot be reached right now. Hosting will keep trying by itself.</Trans>
        </p>
      ) : null}

      {status.state === 'starting' ? (
        <p role="status" className="rounded-xl bg-surface-low p-4 text-sm text-on-surface-variant">
          <Trans>Connecting to the Main Storage…</Trans>
        </p>
      ) : null}

      {status.readOnly ? (
        <p role="status" className="rounded-xl bg-surface-low p-4 text-sm text-on-surface-variant">
          <Trans>
            Storage settings come from environment variables and cannot be changed until a master key (AUDIOBOOK_MASTER_KEY or AUDIOBOOK_MASTER_KEY_FILE) is set and Hosting restarts.
          </Trans>
        </p>
      ) : !status.hasMasterKey ? (
        <p role="status" className="rounded-xl bg-surface-low p-4 text-sm text-on-surface-variant">
          <Trans>
            No master key is set (AUDIOBOOK_MASTER_KEY or AUDIOBOOK_MASTER_KEY_FILE). Storage kinds with secrets cannot be saved; folder Storage needs none.
          </Trans>
        </p>
      ) : null}

      {removable.length > 0 ? (
        <div role="status" className="grid gap-2 rounded-xl bg-surface-low p-4 text-sm text-on-surface-variant">
          <p>
            <Trans>Storage settings have been copied into the database. You can now remove these environment variables:</Trans>
          </p>
          <ul className="flex flex-wrap gap-2 font-mono text-xs text-on-surface">
            {removable.map((name) => (
              <li key={name} className="rounded-md bg-surface-high px-2 py-1 break-all">
                {name}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </div>
  );
}
