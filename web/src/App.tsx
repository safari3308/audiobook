import { lazy, Suspense } from 'react';
import { Navigate, Route, Routes } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import { AdminIndexRedirect, AdminShell } from './components/AdminShell';
import { HostingRoot } from './components/HostingRoot';
import { HostingShell } from './components/HostingShell';
import { LoadBoundary } from './components/LoadBoundary';
import { StudioShell } from './components/StudioShell';
import { useAppInfo } from './hooks/useAppInfo';
import { useUiLocale } from './hooks/useUiLocale';
import { AdminBooksPage } from './pages/AdminBooksPage';
import { AdminMovesPage } from './pages/AdminMovesPage';
import { AdminStoragesPage } from './pages/AdminStoragesPage';
import { AdminStudiosPage } from './pages/AdminStudiosPage';
import { BookPage } from './pages/BookPage';
import { BooksPage } from './pages/BooksPage';
import { PreviewPage } from './pages/PreviewPage';
import { DownloadsPage } from './pages/DownloadsPage';
import { LibraryPage } from './pages/LibraryPage';
import { ListenBookPage } from './pages/ListenBookPage';
import { ListenPage } from './pages/ListenPage';
import { ReaderSettingsPage } from './pages/ReaderSettingsPage';
import { ReadingPage } from './pages/ReadingPage';
import { SignInPage } from './pages/SignInPage';

// The editor is only Studio's, so it is loaded with the first Chapter page, never on a phone.
const ChapterPage = lazy(() => import('./pages/ChapterPage').then((m) => ({ default: m.ChapterPage })));

export default function App() {
  const state = useAppInfo();
  const { locale, setLocale } = useUiLocale();

  if (state.status === 'loading') {
    return (
      <p role="status" className="p-6 text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  if (state.status === 'signed-out') {
    return <SignInPage locale={locale} onLocaleChange={setLocale} />;
  }
  if (state.status === 'error') {
    return (
      <p role="alert" className="p-6 text-error">
        <Trans>Could not reach the server.</Trans> {state.message}
      </p>
    );
  }

  if (state.info.mode === 'studio') {
    return (
      <Routes>
        <Route element={<StudioShell />}>
          <Route index element={<BooksPage locale={locale} onLocaleChange={setLocale} />} />
          <Route path="books/:id" element={<BookPage />}>
            <Route
              path="chapters/:cid"
              element={
                <LoadBoundary>
                  <Suspense
                    fallback={
                      <p role="status" className="p-6 text-on-surface-variant">
                        <Trans>Loading…</Trans>
                      </p>
                    }
                  >
                    <ChapterPage />
                  </Suspense>
                </LoadBoundary>
              }
            />
            <Route path="preview/:cid" element={<PreviewPage />} />
          </Route>
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      </Routes>
    );
  }

  return (
    <Routes>
      <Route element={<HostingRoot />}>
        <Route element={<HostingShell />}>
          <Route index element={<LibraryPage />} />
          <Route path="books/:id" element={<ListenBookPage />} />
          <Route path="books/:id/chapters/:cid" element={<ListenPage />} />
          <Route path="reading" element={<ReadingPage />} />
          <Route path="downloads" element={<DownloadsPage />} />
          <Route path="settings" element={<ReaderSettingsPage locale={locale} onLocaleChange={setLocale} />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
        <Route path="admin" element={<AdminShell />}>
          <Route index element={<AdminIndexRedirect />} />
          <Route path="books" element={<AdminBooksPage />} />
          <Route path="storages" element={<AdminStoragesPage />} />
          <Route path="moves" element={<AdminMovesPage />} />
          <Route path="studios" element={<AdminStudiosPage />} />
          <Route path="*" element={<Navigate to="/admin" replace />} />
        </Route>
      </Route>
    </Routes>
  );
}
