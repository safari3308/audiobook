import { Outlet, useLocation } from 'react-router-dom';
import type { ReactNode } from 'react';
import { Trans } from '@lingui/react/macro';
import type { UILocale } from '../i18n';
import { loginUrl } from '../api/auth';
import { useBookmarkFlush } from '../hooks/useBookmarkFlush';
import { useMe } from '../hooks/useMe';
import { BottomNav } from './BottomNav';
import { BottomStack } from './BottomStack';
import { ListeningSession } from './ListeningSession';
import { LanguageSwitch } from './LanguageSwitch';
import { PlayerDock } from './PlayerDock';

interface Props {
  locale: UILocale;
  onLocaleChange: (next: UILocale) => void;
}

/** Mobile-first Hosting layout: header, page content, bottom navigation. */
export function HostingShell({ locale, onLocaleChange }: Props) {
  const { pathname } = useLocation();
  const titles: Record<string, ReactNode> = {
    '/': <Trans>Library</Trans>,
    '/reading': <Trans>Reading</Trans>,
    '/downloads': <Trans>Downloads</Trans>,
    '/settings': <Trans>Settings</Trans>,
    '/admin': <Trans>Admin</Trans>,
  };
  const title = titles[pathname];
  const me = useMe();
  const open = me.status !== 'loading' && me.status !== 'signed-out' && me.status !== 'unavailable';
  useBookmarkFlush(open);
  return (
    <div className="mx-auto flex min-h-dvh max-w-3xl flex-col">
      <header className="flex flex-wrap items-center justify-between gap-2 px-5 py-4 wrap-anywhere">
        <h1 className="text-xl font-semibold">
          <Trans>Audiobook</Trans>
        </h1>
        <LanguageSwitch locale={locale} onChange={onLocaleChange} />
      </header>
      <main tabIndex={-1} className="flex-1 px-5 pb-[calc(var(--bottom-stack,5rem)+1rem)] wrap-anywhere focus:outline-none">
        {me.status === 'loading' ? (
          <p role="status" className="text-on-surface-variant">
            <Trans>Loading…</Trans>
          </p>
        ) : me.status === 'signed-out' ? (
          <div className="grid gap-4 rounded-2xl bg-surface-low p-5">
            <p>
              <Trans>Sign in to open the library.</Trans>
            </p>
            <a
              href={loginUrl}
              className="inline-flex min-h-11 items-center justify-center rounded-full bg-accent px-5 font-semibold text-on-primary"
            >
              <Trans>Sign in</Trans>
            </a>
          </div>
        ) : me.status === 'unavailable' ? (
          <p role="alert" className="rounded-2xl bg-surface-low p-4 text-on-surface-variant">
            <Trans>Sign-in is not set up yet, so the Library is closed.</Trans>
          </p>
        ) : (
          <>
            {title ? <h2 className="mb-4 text-lg font-semibold">{title}</h2> : null}
            <Outlet context={{ me: me.status === 'signed-in' ? me.me : null }} />
            <ListeningSession />
          </>
        )}
      </main>
      <BottomStack navigation={<BottomNav />}>{open ? <PlayerDock /> : null}</BottomStack>
    </div>
  );
}
