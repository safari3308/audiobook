import { useRef, useState } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { ConnectedStudio } from '../api/admin';
import type { StudiosController } from '../components/adminContext';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { LibraryAdmin } from '../components/LibraryAdmin';
import { PairingCodeCard } from '../components/PairingCodeCard';
import { useAdminLibrary } from '../hooks/useAdminLibrary';
import { useAudioMoves } from '../hooks/useAudioMoves';
import { useStorageSettings } from '../hooks/useStorageSettings';
import { useStudios } from '../hooks/useStudios';

/** Connect a Studio and manage connected Studios (shared by AdminPage and /admin/studios). */
export function AdminStudiosSection({ state, code, busy, failed, create, revoke }: StudiosController) {
  const { t, i18n } = useLingui();
  const [asked, setAsked] = useState<ConnectedStudio | null>(null);
  const heading = useRef<HTMLHeadingElement>(null);

  if (state.status === 'loading') {
    return (
      <p role="status" className="text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  if (state.status === 'forbidden') {
    return (
      <p role="alert" className="rounded-2xl bg-surface-low p-4 text-on-surface-variant">
        <Trans>Only an Admin can open this page.</Trans>
      </p>
    );
  }
  if (state.status === 'error') {
    return (
      <p role="alert" className="text-error">
        <Trans>Could not reach the server.</Trans>
      </p>
    );
  }

  const { studios, sharedToken } = state.data;
  const day = (value: string) => new Date(value).toLocaleDateString(i18n.locale, { dateStyle: 'medium' });

  /** The row goes away with its button, so the focus moves to the list's heading. */
  async function remove(studio: ConnectedStudio) {
    if (await revoke(studio.id)) heading.current?.focus();
  }

  return (
    <div className="grid gap-5">
      <section className="grid gap-3 rounded-2xl bg-surface-low p-4" aria-label={t`Connect a Studio`}>
        <p className="text-sm text-on-surface-variant">
          <Trans>A connected Studio can publish, replace, list and remove every book here.</Trans>
        </p>
        <button type="button" disabled={busy} onClick={() => void create()} className="min-h-11 rounded-full bg-accent px-5 text-sm font-semibold text-on-primary disabled:opacity-50">
          <Trans>Connect a Studio</Trans>
        </button>
        {code ? <PairingCodeCard code={code} /> : null}
        {!code && state.data.code.state === 'cancelled' ? (
          <p role="status" className="rounded-xl bg-surface-high p-3 text-sm">
            <Trans>Cancelled after wrong tries. Create a new code.</Trans>
          </p>
        ) : null}
        {failed ? (
          <p role="alert" className="text-sm text-error">
            <Trans>That did not work. Try again.</Trans>
          </p>
        ) : null}
      </section>

      {sharedToken ? (
        <p className="rounded-xl bg-surface-low p-4 text-sm text-on-surface-variant">
          <Trans>A shared publish token is accepted too. To switch it off, remove AUDIOBOOK_PUBLISH_TOKEN from the server's settings and restart it.</Trans>
        </p>
      ) : null}

      <section className="grid gap-3">
        <h3 ref={heading} tabIndex={-1} className="font-semibold">
          <Trans>Connected Studios</Trans>
        </h3>
        {studios.length === 0 ? (
          <div className="grid gap-2 rounded-xl bg-surface-low p-4 text-sm text-on-surface-variant">
            <p>
              <Trans>No Studio is connected yet. To connect one:</Trans>
            </p>
            <ol className="grid list-decimal gap-1 pl-5">
              <li>
                <Trans>Press "Connect a Studio" above. A code appears.</Trans>
              </li>
              <li>
                <Trans>In Studio, open a book, then Publish. Type this website's address and the code.</Trans>
              </li>
              <li>
                <Trans>Press Connect. Studio can then publish.</Trans>
              </li>
            </ol>
          </div>
        ) : (
          <ul className="grid gap-3">
            {studios.map((studio) => {
              const { name, createdBy } = studio;
              const connected = day(studio.createdAt);
              const used = day(studio.lastUsedAt);
              const expires = day(studio.expiresAt);
              return (
                <li key={studio.id} className="grid gap-2 rounded-xl bg-surface-low p-4 text-sm">
                  <p className="font-medium">
                    {name}
                    {studio.expired ? (
                      <span className="ml-2 rounded-full bg-surface-highest px-2 py-0.5 text-xs text-error">
                        <Trans>Expired</Trans>
                      </span>
                    ) : null}
                  </p>
                  <p className="grid text-on-surface-variant">
                    <span>
                      <Trans>Connected on {connected} by {createdBy}</Trans>
                    </span>
                    <span>
                      <Trans>Last used: {used}</Trans>
                    </span>
                    <span>{studio.expired ? <Trans>Expired on {expires}</Trans> : <Trans>Expires on {expires}</Trans>}</span>
                  </p>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => (studio.expired ? void remove(studio) : setAsked(studio))}
                    aria-label={studio.expired ? t`Remove ${name}` : t`Revoke ${name}`}
                    className="min-h-11 justify-self-start rounded-full bg-surface-high px-5 text-error disabled:opacity-50"
                  >
                    {studio.expired ? <Trans>Remove</Trans> : <Trans>Revoke</Trans>}
                  </button>
                </li>
              );
            })}
          </ul>
        )}
      </section>

      {asked ? (
        <ConfirmDialog
          title={t`Revoke this Studio?`}
          confirmLabel={t`Revoke`}
          onCancel={() => setAsked(null)}
          onConfirm={() => {
            const studio = asked;
            setAsked(null);
            void remove(studio);
          }}
        >
          <Trans>"{asked.name}" can no longer publish from now on. Books already published stay.</Trans>
        </ConfirmDialog>
      ) : null}
    </div>
  );
}

/** Hosting's Admin page: connect a Studio, manage Storages, published Books and Audio Moves. */
export function AdminPage() {
  const studios = useStudios();
  const library = useAdminLibrary();
  const settings = useStorageSettings(library.storages, library.status, library.retry);
  // With one Storage there is nowhere to move to, and the page shows nothing about it.
  const moves = useAudioMoves((library.storages?.filter((s) => s.configured).length ?? 0) > 1, library.retry);

  if (studios.state.status !== 'ready') {
    return <AdminStudiosSection {...studios} />;
  }

  return (
    <div className="grid gap-5">
      <AdminStudiosSection {...studios} />
      <LibraryAdmin {...library} moves={moves} settings={settings} />
    </div>
  );
}
