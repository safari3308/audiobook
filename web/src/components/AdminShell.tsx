import type { ReactNode } from 'react';
import { Link, NavLink, Outlet, useLocation } from 'react-router-dom';
import { ArrowLeft, ArrowRightLeft, BookOpen, HardDrive, Laptop } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { Me } from '../api/auth';
import { useAdminLibrary } from '../hooks/useAdminLibrary';
import { isActive, useAudioMoves } from '../hooks/useAudioMoves';
import { useBookmarkFlush } from '../hooks/useBookmarkFlush';
import { useMe } from '../hooks/useMe';
import { useStorageSettings } from '../hooks/useStorageSettings';
import { useStudios } from '../hooks/useStudios';
import { getProfileSummary } from '../lib/profile';
import { AdminContext } from './adminContext';
import { AuthGate } from './AuthGate';
import { BottomNav } from './BottomNav';
import { BottomStack } from './BottomStack';
import { ListeningSession } from './ListeningSession';
import { PlayerDock } from './PlayerDock';
import { ProfileMenu } from './ProfileMenu';

interface NavItem {
  to: string;
  label: ReactNode;
  icon: typeof BookOpen;
  badge?: number;
}

const sidebarLinkClass = ({ isActive: active }: { isActive: boolean }) =>
  `flex min-h-11 items-center gap-3 rounded-xl px-3 text-sm font-medium transition-colors ${
    active ? 'bg-accent text-on-primary' : 'text-on-surface-variant hover:bg-surface-high hover:text-on-surface'
  }`;

const tabLinkClass = ({ isActive: active }: { isActive: boolean }) =>
  `flex min-h-11 shrink-0 items-center gap-2 whitespace-nowrap rounded-full px-4 text-sm font-medium transition-colors ${
    active ? 'bg-accent text-on-primary' : 'bg-surface-low text-on-surface-variant hover:bg-surface-high'
  }`;

/**
 * Responsive Hosting Admin shell (spec 040).
 * Desktop (>= 1024 px): wide max-w-7xl workspace with fixed left sidebar and no BottomNav.
 * Mobile (< 1024 px): compact header with ProfileMenu, horizontal section tabs, and 3-item BottomNav.
 */
export function AdminShell() {
  const meState = useMe();
  const open = meState.status !== 'loading' && meState.status !== 'signed-out' && meState.status !== 'unavailable';
  const me = meState.status === 'signed-in' ? meState.me : null;
  useBookmarkFlush(open);

  if (!open) {
    return (
      <div className="mx-auto flex min-h-dvh max-w-3xl flex-col">
        <header className="flex items-center justify-between gap-2 px-5 py-4">
          <div className="flex items-center gap-2">
            <h1 className="text-xl font-semibold">
              <Trans>Audiobook</Trans>
            </h1>
            <AdminBadge />
          </div>
        </header>
        <main tabIndex={-1} className="flex-1 px-5 pb-[calc(var(--bottom-stack,5rem)+1rem)] focus:outline-none">
          <AuthGate status={meState.status} />
        </main>
        <BottomStack navigation={<div className="lg:hidden"><BottomNav /></div>}>{null}</BottomStack>
      </div>
    );
  }

  if (me && me.role !== 'admin') {
    return <ForbiddenShell me={me} />;
  }

  return <AdminWorkspace me={me} />;
}

function AdminBadge() {
  return (
    <span className="rounded-full bg-surface-highest px-2.5 py-0.5 text-xs font-semibold text-primary">
      <Trans>Admin</Trans>
    </span>
  );
}

function ForbiddenShell({ me }: { me: Me | null }) {
  return (
    <div className="mx-auto flex min-h-dvh max-w-3xl flex-col">
      <header className="flex items-center justify-between gap-2 px-5 py-4">
        <div className="flex items-center gap-2">
          <h1 className="text-xl font-semibold">
            <Trans>Audiobook</Trans>
          </h1>
          <AdminBadge />
        </div>
        <ProfileMenu me={me} />
      </header>
      <main tabIndex={-1} className="flex-1 px-5 pb-[calc(var(--bottom-stack,5rem)+1rem)] focus:outline-none">
        <div className="grid gap-4">
          <p role="alert" className="rounded-2xl bg-surface-low p-4 text-on-surface-variant">
            <Trans>Only an Admin can open this page.</Trans>
          </p>
          <Link to="/" className="inline-flex min-h-11 items-center gap-2 justify-self-start rounded-full bg-surface-high px-5 text-sm font-medium">
            <ArrowLeft size={16} aria-hidden="true" />
            <Trans>Back to Library</Trans>
          </Link>
        </div>
        <ListeningSession />
      </main>
      <BottomStack navigation={<div className="lg:hidden"><BottomNav /></div>}>
        <PlayerDock />
      </BottomStack>
    </div>
  );
}

function AdminWorkspace({ me }: { me: Me | null }) {
  const { t } = useLingui();
  const { pathname } = useLocation();
  const studios = useStudios();
  const library = useAdminLibrary();
  const settings = useStorageSettings(library.storages, library.status, library.retry);
  const moves = useAudioMoves((library.storages?.filter((s) => s.configured).length ?? 0) > 1, library.retry);

  const activeMoves = moves.moves?.filter(isActive).length ?? 0;
  const profile = getProfileSummary(me);
  const profileName = profile.displayName ?? t`Listener`;

  const navItems: NavItem[] = [
    { to: '/admin/books', label: <Trans>Books</Trans>, icon: BookOpen },
    { to: '/admin/storages', label: <Trans>Storages</Trans>, icon: HardDrive },
    { to: '/admin/moves', label: <Trans>Moves</Trans>, icon: ArrowRightLeft, badge: activeMoves },
    { to: '/admin/studios', label: <Trans>Studios</Trans>, icon: Laptop },
  ];

  const titles: Record<string, ReactNode> = {
    '/admin/books': <Trans>Books</Trans>,
    '/admin/storages': <Trans>Storages</Trans>,
    '/admin/moves': <Trans>Moves</Trans>,
    '/admin/studios': <Trans>Studios</Trans>,
  };
  const pageTitle = titles[pathname];

  const forbidden = studios.state.status === 'forbidden';

  return (
    <AdminContext.Provider value={{ me, studios, library, settings, moves }}>
      <div className="mx-auto flex min-h-dvh max-w-7xl flex-col lg:flex-row">
        <aside className="hidden lg:sticky lg:top-0 lg:flex lg:h-dvh lg:w-64 lg:shrink-0 lg:flex-col lg:border-r lg:border-surface-high lg:bg-surface-low">
          <div className="flex items-center gap-2 px-5 py-5">
            <h1 className="text-xl font-semibold">
              <Trans>Audiobook</Trans>
            </h1>
            <AdminBadge />
          </div>

          <nav aria-label={t`Admin sections`} className="grid gap-1 px-3">
            {navItems.map(({ to, label, icon: Icon, badge }) => (
              <NavLink key={to} to={to} className={sidebarLinkClass}>
                {({ isActive: active }) => (
                  <>
                    <Icon size={18} aria-hidden="true" className="shrink-0" />
                    <span className="min-w-0 flex-1 truncate">{label}</span>
                    {badge && badge > 0 ? (
                      <span
                        className={`rounded-full px-2 py-0.5 text-xs font-semibold tabular-nums ${
                          active ? 'bg-on-primary/20 text-on-primary' : 'bg-accent text-on-primary'
                        }`}
                      >
                        <span className="sr-only">{t`${badge} active`}</span>
                        <span aria-hidden="true">{badge}</span>
                      </span>
                    ) : null}
                  </>
                )}
              </NavLink>
            ))}
          </nav>

          <div className="mt-auto grid gap-2 border-t border-surface-high p-3">
            <Link
              to="/"
              className="flex min-h-11 items-center gap-3 rounded-xl px-3 text-sm font-medium text-on-surface-variant transition-colors hover:bg-surface-high hover:text-on-surface"
            >
              <ArrowLeft size={18} aria-hidden="true" className="shrink-0" />
              <span>
                <Trans>Back to Library</Trans>
              </span>
            </Link>
            <Link
              to="/settings"
              aria-label={t`Settings`}
              className="flex min-h-11 items-center gap-3 rounded-xl px-3 py-2 transition-colors hover:bg-surface-high"
            >
              <span
                aria-hidden="true"
                className="flex size-8 shrink-0 items-center justify-center rounded-full bg-surface-high text-xs font-semibold text-primary"
              >
                {profile.initial}
              </span>
              <span className="min-w-0 flex-1">
                <span className="block truncate text-sm font-medium text-on-surface">{profileName}</span>
                {profile.email ? (
                  <span className="block truncate text-xs text-on-surface-variant">{profile.email}</span>
                ) : null}
              </span>
            </Link>
          </div>
        </aside>

        <div className="flex min-w-0 flex-1 flex-col">
          <header className="flex items-center justify-between gap-2 px-5 py-4 lg:hidden">
            <div className="flex items-center gap-2">
              <h1 className="text-xl font-semibold">
                <Trans>Audiobook</Trans>
              </h1>
              <AdminBadge />
            </div>
            <ProfileMenu me={me} />
          </header>

          <nav aria-label={t`Admin sections`} className="flex gap-2 overflow-x-auto px-5 pb-3 lg:hidden">
            {navItems.map(({ to, label, icon: Icon, badge }) => (
              <NavLink key={to} to={to} className={tabLinkClass}>
                {({ isActive: active }) => (
                  <>
                    <Icon size={16} aria-hidden="true" className="shrink-0" />
                    <span>{label}</span>
                    {badge && badge > 0 ? (
                      <span
                        className={`rounded-full px-1.5 py-0.5 text-xs font-semibold tabular-nums ${
                          active ? 'bg-on-primary/20 text-on-primary' : 'bg-accent text-on-primary'
                        }`}
                      >
                        <span className="sr-only">{t`${badge} active`}</span>
                        <span aria-hidden="true">{badge}</span>
                      </span>
                    ) : null}
                  </>
                )}
              </NavLink>
            ))}
          </nav>

          <main
            tabIndex={-1}
            className="min-w-0 flex-1 px-5 py-4 pb-[calc(var(--bottom-stack,5rem)+1rem)] wrap-anywhere focus:outline-none lg:px-8 lg:py-6 lg:pb-[calc(var(--bottom-stack,0px)+2rem)]"
          >
            {pageTitle ? <h2 className="mb-6 hidden text-2xl font-bold tracking-tight lg:block">{pageTitle}</h2> : null}
            {forbidden ? (
              <div className="grid gap-4">
                <p role="alert" className="rounded-2xl bg-surface-low p-4 text-on-surface-variant">
                  <Trans>Only an Admin can open this page.</Trans>
                </p>
                <Link to="/" className="inline-flex min-h-11 items-center gap-2 justify-self-start rounded-full bg-surface-high px-5 text-sm font-medium lg:hidden">
                  <ArrowLeft size={16} aria-hidden="true" />
                  <Trans>Back to Library</Trans>
                </Link>
              </div>
            ) : (
              <Outlet context={{ me }} />
            )}
            <ListeningSession />
          </main>
        </div>
      </div>
      <BottomStack navigation={<div className="lg:hidden"><BottomNav /></div>}>
        <PlayerDock />
      </BottomStack>
    </AdminContext.Provider>
  );
}
