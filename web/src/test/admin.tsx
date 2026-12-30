import { vi } from 'vitest';
import { Navigate, Route, Routes } from 'react-router-dom';
import { AdminIndexRedirect, AdminShell } from '../components/AdminShell';
import { HostingRoot } from '../components/HostingRoot';
import { AdminBooksPage } from '../pages/AdminBooksPage';
import { AdminMovesPage } from '../pages/AdminMovesPage';
import { AdminStoragesPage } from '../pages/AdminStoragesPage';
import { AdminStudiosPage } from '../pages/AdminStudiosPage';
import { renderWithProviders } from './helpers';

/** Renders the full Hosting Admin route tree inside HostingRoot and AdminShell. */
export function renderAdmin(route = '/admin/books') {
  return renderWithProviders(
    <Routes>
      <Route element={<HostingRoot />}>
        <Route path="/" element={<p>Library home</p>} />
        <Route path="/settings" element={<p>Settings home</p>} />
        <Route path="/admin" element={<AdminShell />}>
          <Route index element={<AdminIndexRedirect />} />
          <Route path="books" element={<AdminBooksPage />} />
          <Route path="storages" element={<AdminStoragesPage />} />
          <Route path="moves" element={<AdminMovesPage />} />
          <Route path="studios" element={<AdminStudiosPage />} />
          <Route path="*" element={<Navigate to="/admin" replace />} />
        </Route>
      </Route>
    </Routes>,
    route,
  );
}

/** Stubs window.matchMedia so tests can exercise desktop (>= 1024 px) and mobile (< 1024 px) views. */
export function stubMatchMedia(matches: boolean) {
  vi.stubGlobal(
    'matchMedia',
    vi.fn((query: string) => ({
      matches,
      media: query,
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  );
}
