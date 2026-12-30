import { Navigate, useNavigate } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import { useAdminContext } from '../components/adminContext';
import { LibraryAdmin } from '../components/LibraryAdmin';
import { AdminStudiosSection } from './AdminPage';

/** Redirects `/admin` to `/admin/storages` when the Library is not ready, otherwise `/admin/books`. */
export function AdminIndexRedirect() {
  const { library } = useAdminContext();
  if (library.storages === null && !library.unanswered) {
    return (
      <p role="status" className="text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  const target = library.status && library.status.state !== 'ready' ? '/admin/storages' : '/admin/books';
  return <Navigate to={target} replace />;
}

export function AdminBooksRoute() {
  const { library, moves, settings } = useAdminContext();
  const navigate = useNavigate();
  return (
    <div className="grid gap-5">
      <LibraryAdmin
        {...library}
        moves={moves}
        settings={settings}
        section="books"
        onMoved={() => void navigate('/admin/moves')}
      />
    </div>
  );
}

export function AdminStoragesRoute() {
  const { library, moves, settings } = useAdminContext();
  return (
    <div className="grid gap-5">
      <LibraryAdmin {...library} moves={moves} settings={settings} section="storages" />
    </div>
  );
}

export function AdminMovesRoute() {
  const { library, moves, settings } = useAdminContext();
  return (
    <div className="grid gap-5">
      <LibraryAdmin {...library} moves={moves} settings={settings} section="moves" />
    </div>
  );
}

export function AdminStudiosRoute() {
  const { studios } = useAdminContext();
  return <AdminStudiosSection {...studios} />;
}
