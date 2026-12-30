import { useRef, useState } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { ConnectedStudio } from '../api/admin';
import { useAdminContext } from '../components/adminContext';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { PairingCodeCard } from '../components/PairingCodeCard';
import { useMediaQuery } from '../hooks/useMediaQuery';

/** Hosting Admin Studios page (`/admin/studios`, spec 040 FR-11). */
export function AdminStudiosPage() {
  const { studios: controller } = useAdminContext();
  const { state, code, busy, failed, create, revoke } = controller;
  const { t, i18n } = useLingui();
  const isDesktop = useMediaQuery('(min-width: 1024px)');
  const [asked, setAsked] = useState<ConnectedStudio | null>(null);
  const heading = useRef<HTMLHeadingElement>(null);

  if (state.status === 'loading') {
    return (
      <p role="status" className="text-sm text-on-surface-variant">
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
      <p role="alert" className="text-sm text-error">
        <Trans>Could not reach the server.</Trans>
      </p>
    );
  }

  const { studios, sharedToken } = state.data;
  const day = (value: string) => new Date(value).toLocaleDateString(i18n.locale, { dateStyle: 'medium' });

  /** The row goes away with its button, so focus moves to the list's heading. */
  async function remove(studio: ConnectedStudio) {
    if (await revoke(studio.id)) heading.current?.focus();
  }

  return (
    <div className="grid gap-6">
      <section className="grid gap-4 rounded-2xl border border-surface-high bg-surface-low p-5" aria-label={t`Connect a Studio`}>
        <div className="grid gap-1">
          <h3 className="text-base font-semibold">
            <Trans>Connect a Studio</Trans>
          </h3>
          <p className="text-sm text-on-surface-variant">
            <Trans>A connected Studio can publish, replace, list and remove every book here.</Trans>
          </p>
        </div>
        <button
          type="button"
          disabled={busy}
          onClick={() => void create()}
          className="min-h-11 justify-self-start rounded-full bg-accent px-5 text-sm font-semibold text-on-primary hover:opacity-90 disabled:opacity-50"
        >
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
        <p className="rounded-xl border border-surface-high bg-surface-low p-4 text-sm text-on-surface-variant">
          <Trans>
            A shared publish token is accepted too. To switch it off, remove AUDIOBOOK_PUBLISH_TOKEN from the server's settings and restart it.
          </Trans>
        </p>
      ) : null}

      <section className="grid gap-3">
        <h3 ref={heading} tabIndex={-1} className="text-base font-semibold focus:outline-none">
          <Trans>Connected Studios</Trans>
        </h3>
        {studios.length === 0 ? (
          <div className="grid gap-2 rounded-2xl border border-surface-high bg-surface-low p-5 text-sm text-on-surface-variant">
            <p className="font-medium text-on-surface">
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
        ) : isDesktop ? (
          <div className="overflow-x-auto rounded-2xl border border-surface-high bg-surface-low">
            <table className="w-full border-collapse text-left text-sm">
              <thead className="border-b border-surface-high bg-surface-container text-xs font-semibold uppercase tracking-wide text-on-surface-variant">
                <tr>
                  <th scope="col" className="px-4 py-3">
                    <Trans>Name</Trans>
                  </th>
                  <th scope="col" className="px-4 py-3">
                    <Trans>Status</Trans>
                  </th>
                  <th scope="col" className="px-4 py-3">
                    <Trans>Connected on & by</Trans>
                  </th>
                  <th scope="col" className="px-4 py-3">
                    <Trans>Last used</Trans>
                  </th>
                  <th scope="col" className="px-4 py-3">
                    <Trans>Expires</Trans>
                  </th>
                  <th scope="col" className="px-4 py-3 text-right">
                    <Trans>Actions</Trans>
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-surface-high/60">
                {studios.map((studio) => {
                  const { name, createdBy } = studio;
                  const connected = day(studio.createdAt);
                  const used = day(studio.lastUsedAt);
                  const expires = day(studio.expiresAt);
                  return (
                    <tr key={studio.id} className="hover:bg-surface-high/40">
                      <td className="px-4 py-3 font-medium text-on-surface">{name}</td>
                      <td className="px-4 py-3">
                        {studio.expired ? (
                          <span className="inline-flex rounded-full bg-surface-highest px-2.5 py-0.5 text-xs font-medium text-error">
                            <Trans>Expired</Trans>
                          </span>
                        ) : (
                          <span className="inline-flex rounded-full bg-accent/20 px-2.5 py-0.5 text-xs font-medium text-primary">
                            <Trans>Active</Trans>
                          </span>
                        )}
                      </td>
                      <td className="px-4 py-3 text-on-surface-variant">
                        <Trans>
                          Connected on {connected} by {createdBy}
                        </Trans>
                      </td>
                      <td className="px-4 py-3 tabular-nums text-on-surface-variant">{used}</td>
                      <td className="px-4 py-3 tabular-nums text-on-surface-variant">
                        {studio.expired ? <Trans>Expired on {expires}</Trans> : <Trans>Expires on {expires}</Trans>}
                      </td>
                      <td className="px-4 py-3 text-right">
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => (studio.expired ? void remove(studio) : setAsked(studio))}
                          aria-label={studio.expired ? t`Remove ${name}` : t`Revoke ${name}`}
                          className="min-h-9 rounded-full bg-surface-high px-4 text-xs font-medium text-error hover:bg-surface-highest disabled:opacity-50"
                        >
                          {studio.expired ? <Trans>Remove</Trans> : <Trans>Revoke</Trans>}
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        ) : (
          <ul className="grid gap-3">
            {studios.map((studio) => {
              const { name, createdBy } = studio;
              const connected = day(studio.createdAt);
              const used = day(studio.lastUsedAt);
              const expires = day(studio.expiresAt);
              return (
                <li key={studio.id} className="grid gap-2.5 rounded-2xl border border-surface-high bg-surface-low p-4 text-sm">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <p className="font-semibold text-on-surface">{name}</p>
                    {studio.expired ? (
                      <span className="rounded-full bg-surface-highest px-2.5 py-0.5 text-xs font-medium text-error">
                        <Trans>Expired</Trans>
                      </span>
                    ) : (
                      <span className="rounded-full bg-accent/20 px-2.5 py-0.5 text-xs font-medium text-primary">
                        <Trans>Active</Trans>
                      </span>
                    )}
                  </div>
                  <p className="grid gap-0.5 text-on-surface-variant">
                    <span>
                      <Trans>
                        Connected on {connected} by {createdBy}
                      </Trans>
                    </span>
                    <span className="tabular-nums">
                      <Trans>Last used: {used}</Trans>
                    </span>
                    <span className="tabular-nums">
                      {studio.expired ? <Trans>Expired on {expires}</Trans> : <Trans>Expires on {expires}</Trans>}
                    </span>
                  </p>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => (studio.expired ? void remove(studio) : setAsked(studio))}
                    aria-label={studio.expired ? t`Remove ${name}` : t`Revoke ${name}`}
                    className="min-h-11 justify-self-start rounded-full bg-surface-high px-5 font-medium text-error disabled:opacity-50"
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
