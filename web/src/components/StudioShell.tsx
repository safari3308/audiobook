import { Outlet } from 'react-router-dom';
import { SessionNotice } from './SessionNotice';

/** Studio layout: the page fills the window. Desktop only (minimum width 1024 px). */
export function StudioShell() {
  return (
    <main className="flex h-dvh min-w-[1024px] flex-col overflow-hidden bg-background">
      <SessionNotice />
      <div className="min-h-0 flex-1">
        <Outlet />
      </div>
    </main>
  );
}
