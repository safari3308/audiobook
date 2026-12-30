import { Outlet, useLocation } from 'react-router-dom';
import type { ReactNode } from 'react';
import { Trans } from '@lingui/react/macro';
import { AuthGate } from './AuthGate';
import { useHostingAuth } from './hostingContext';
import { ProfileMenu } from './ProfileMenu';

/** Mobile-first Hosting layout: header and page content inside HostingRoot. */
export function HostingShell() {
  const { pathname } = useLocation();
  const titles: Record<string, ReactNode> = {
    '/': <Trans>Library</Trans>,
    '/reading': <Trans>Reading</Trans>,
    '/downloads': <Trans>Downloads</Trans>,
    '/settings': <Trans>Settings</Trans>,
  };
  const title = titles[pathname];
  const { meState, me, open } = useHostingAuth();
  return (
    <div className="mx-auto flex min-h-dvh max-w-3xl flex-col">
      <header className="flex flex-wrap items-center justify-between gap-2 px-5 py-4 wrap-anywhere">
        <h1 className="text-xl font-semibold">
          <Trans>Audiobook</Trans>
        </h1>
        {open ? <ProfileMenu me={me} /> : null}
      </header>
      <main tabIndex={-1} className="flex-1 px-5 pb-[calc(var(--bottom-stack,5rem)+1rem)] wrap-anywhere focus:outline-none">
        {meState.status === 'loading' || meState.status === 'signed-out' || meState.status === 'unavailable' ? (
          <AuthGate status={meState.status} />
        ) : (
          <>
            {title ? <h2 className="mb-4 text-lg font-semibold">{title}</h2> : null}
            <Outlet context={{ me }} />
          </>
        )}
      </main>
    </div>
  );
}
