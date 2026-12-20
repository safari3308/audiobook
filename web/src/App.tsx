import { Navigate, Route, Routes } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import { HostingShell } from './components/HostingShell';
import { StudioShell } from './components/StudioShell';
import { useAppInfo } from './hooks/useAppInfo';
import { useUiLocale } from './hooks/useUiLocale';
import { BookPage } from './pages/BookPage';
import { BooksPage } from './pages/BooksPage';
import { ChapterPage } from './pages/ChapterPage';
import { PlaceholderPage } from './pages/PlaceholderPage';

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
        <Route element={<StudioShell locale={locale} onLocaleChange={setLocale} />}>
          <Route index element={<BooksPage />} />
          <Route path="books/:id" element={<BookPage />} />
          <Route path="books/:id/chapters/:cid" element={<ChapterPage />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      </Routes>
    );
  }

  return (
    <Routes>
      <Route element={<HostingShell locale={locale} onLocaleChange={setLocale} />}>
        <Route
          index
          element={
            <PlaceholderPage title={<Trans>Library</Trans>}>
              <Trans>Published books will appear here.</Trans>
            </PlaceholderPage>
          }
        />
        <Route path="reading" element={<PlaceholderPage title={<Trans>Reading</Trans>} />} />
        <Route path="downloads" element={<PlaceholderPage title={<Trans>Downloads</Trans>} />} />
        <Route path="settings" element={<PlaceholderPage title={<Trans>Settings</Trans>} />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  );
}
