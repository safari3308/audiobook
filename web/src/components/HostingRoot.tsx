import { Outlet, useMatch } from 'react-router-dom';
import { useBookmarkFlush } from '../hooks/useBookmarkFlush';
import { useMe } from '../hooks/useMe';
import { BottomNav } from './BottomNav';
import { BottomStack } from './BottomStack';
import { HostingAuthContext } from './hostingContext';
import { ListeningSession } from './ListeningSession';
import { PlayerDock } from './PlayerDock';

/**
 * Shared Hosting root layout route owning sign-in state, bookmark flushing,
 * ListeningSession, and PlayerDock so playback survives Hosting <-> Admin navigation.
 */
export function HostingRoot() {
  const meState = useMe();
  const open = meState.status !== 'loading' && meState.status !== 'signed-out' && meState.status !== 'unavailable';
  const me = meState.status === 'signed-in' ? meState.me : null;
  const onAdmin = useMatch('/admin/*') !== null;
  // Offset the desktop PlayerDock only when AdminShell renders its left sidebar.
  const hasAdminSidebar = onAdmin && open && (!me || me.role === 'admin');
  useBookmarkFlush(open);

  return (
    <HostingAuthContext.Provider value={{ meState, me, open }}>
      <Outlet context={{ me }} />
      {open ? <ListeningSession /> : null}
      <BottomStack navigation={onAdmin ? <div className="lg:hidden"><BottomNav /></div> : <BottomNav />}>
        {open ? (
          hasAdminSidebar ? (
            <div className="pointer-events-none mx-auto w-full max-w-7xl lg:pl-64">
              <PlayerDock />
            </div>
          ) : (
            <PlayerDock />
          )
        ) : null}
      </BottomStack>
    </HostingAuthContext.Provider>
  );
}
