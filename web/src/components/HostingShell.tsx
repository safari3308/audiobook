import { Outlet, useLocation } from 'react-router-dom';
import type { ReactNode } from 'react';
import { Trans } from '@lingui/react/macro';
import { useBookmarkFlush } from '../hooks/useBookmarkFlush';
import { useMe } from '../hooks/useMe';
import { AuthGate } from './AuthGate';
import { BottomNav } from './BottomNav';
import { BottomStack } from './BottomStack';
import { ListeningSession } from './ListeningSession';
import { PlayerDock } from './PlayerDock';
import { ProfileMenu } from './ProfileMenu';

/** Mobile-first Hosting layout: header, page content, bottom navigation. */
export function HostingShell() {
  const { pathname } = useLocation();
  const titles: Record<string, ReactNode> = {
    '/': <Trans>Library</Trans>,
    '/reading': <Trans>Reading</Trans>,
    '/downloads': <Trans>Downloads</Trans>,
    '/settings': <Trans>Settings</Trans>,
  };
  const title = titles[pathname];
  const meState = useMe();
  const open = meState.status !== 'loading' && meState.status !== 'signed-out' && meState.status !== 'unavailable';
  const me = meState.status === 'signed-in' ? meState.me : null;
  useBookmarkFlush(open);
  return (
    <div className="mx-auto flex min-h-dvh max-w-3xl flex-col">
      <header className="flex flex-wrap items-center justify-between gap-2 px-5 py-4 wrap-anywhere">
        <h1 className="text-xl font-semibold">
          <Trans>Audiobook</Trans>
        </h1>
        {open ? <ProfileMenu me={me} /> : null}
      </header>
      <main tabIndex={-1} className="flex-1 px-5 pb-[calc(var(--bottom-stack,5rem)+1rem)] wrap-anywhere focus:outline-none">
        {!open ? (
          <AuthGate status={meState.status} />
        ) : (
          <>
            {title ? <h2 className="mb-4 text-lg font-semibold">{title}</h2> : null}
            <Outlet context={{ me }} />
            <ListeningSession />
          </>
        )}
      </main>
      <BottomStack navigation={<BottomNav />}>{open ? <PlayerDock /> : null}</BottomStack>
    </div>
  );
}
