import { Outlet } from 'react-router-dom';
import { SessionNotice } from './SessionNotice';

/** Studio layout: the page fills the window. Desktop only (minimum width 1024 px). */
export function StudioShell() {
  return (
    <main className="h-dvh min-w-[1024px] overflow-hidden bg-background">
      <SessionNotice />
      <Outlet />
    </main>
  );
}
