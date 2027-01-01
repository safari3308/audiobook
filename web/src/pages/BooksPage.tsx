import { useRef, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { Search } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import { ApiError, booksApi, type BookSummary } from '../api/books';
import { BookList } from '../components/BookList';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { SignOutButton } from '../components/SignOutButton';
import { StudioSettings } from '../components/StudioSettings';
import { useBooks } from '../hooks/useBooks';
import { useBookStatuses } from '../hooks/useBookStatuses';
import { useFileDrop } from '../hooks/useFileDrop';
import { useTtsStatus } from '../hooks/useTtsStatus';
import type { UILocale } from '../i18n';
import { listSeriesNames } from '../lib/series';
import { ttsReach } from '../lib/ttsProblem';
import { dropBook } from '../lib/saver';

interface Props {
  locale: UILocale;
  onLocaleChange: (next: UILocale) => void;
}

export function BooksPage({ locale, onLocaleChange }: Props) {
  const books = useBooks();
  const statuses = useBookStatuses(books.status === 'ready' ? books.data : null);
  const tts = useTtsStatus(locale);
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const openLlmSettings = searchParams.get('settings') === 'llm';
  const picker = useRef<HTMLInputElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const [busy, setBusy] = useState(false);
  const { t, i18n } = useLingui();
  const [error, setError] = useState('');
  const [search, setSearch] = useState('');
  const [seriesFilter, setSeriesFilter] = useState('');
  const [groupBySeries, setGroupBySeries] = useState(false);
  const [toDelete, setToDelete] = useState<BookSummary | null>(null);
  const drop = useFileDrop((file) => {
    if (!busy && !toDelete) void importFile(file);
  });

  async function importFile(file: File) {
    setBusy(true);
    setError('');
    try {
      const created = await booksApi.upload(file);
      navigate(`/books/${created.id}`);
    } catch (err) {
      // A proxy in front of Studio takes less than Studio does: the import was never tried.
      if (err instanceof ApiError && err.blockedByProxy) setError(t`This file is too large to send through this address`);
      else setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  async function confirmDelete() {
    if (!toDelete) return;
    const id = toDelete.id;
    setToDelete(null);
    try {
      await booksApi.remove(id);
      dropBook(id);
      books.reload();
      heading.current?.focus(); // the row and its menu button are going away
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  const showList = books.status === 'ready' && books.data.length > 0;
  const seriesNames = showList ? listSeriesNames(books.data, i18n.locale) : [];
  const activeSeries = seriesNames.includes(seriesFilter) ? seriesFilter : '';
  return (
    <div {...drop.props} data-testid="books-page" className="relative flex h-full flex-col">
      <header className="relative z-10 flex h-14 shrink-0 items-center gap-3 border-b border-surface-high px-6">
        <h1 className="text-lg font-semibold">
          <Trans>Audiobook Studio</Trans>
        </h1>
        <button type="button" disabled={busy} onClick={() => picker.current?.click()} className="ml-auto min-h-9 rounded-lg bg-accent px-4 text-sm font-semibold text-on-primary disabled:opacity-50">
          {busy ? <Trans>Importing…</Trans> : <Trans>Import book</Trans>}
        </button>
        <StudioSettings
          locale={locale}
          onLocaleChange={onLocaleChange}
          tts={ttsReach(tts)}
          defaultOpen={openLlmSettings}
          onCloseSettings={() => {
            if (openLlmSettings) {
              const next = new URLSearchParams(searchParams);
              next.delete('settings');
              setSearchParams(next, { replace: true });
            }
          }}
        />
        <SignOutButton />
        <input
          ref={picker}
          type="file"
          accept=".epub,.pdf,.txt,.md,.markdown"
          hidden
          data-testid="import-input"
          onChange={(e) => {
            const file = e.target.files?.[0];
            e.target.value = '';
            if (file) void importFile(file);
          }}
        />
      </header>
      <div className={`min-h-0 flex-1 ${showList ? 'overflow-hidden' : 'overflow-y-auto'}`}>
        <div className={`mx-auto flex max-w-6xl flex-col gap-4 p-6 ${showList ? 'h-full' : ''}`}>
          <div className="flex shrink-0 items-baseline justify-between gap-4">
            <h2 ref={heading} tabIndex={-1} className="text-2xl font-semibold outline-none">
              <Trans>Books</Trans>
            </h2>
            <p className="text-xs text-outline">
              <Trans>EPUB, PDF, TXT or Markdown. You can also drop a file anywhere on this page.</Trans>
            </p>
          </div>
          {error ? (
            <p role="alert" className="shrink-0 text-error">
              {error}
            </p>
          ) : null}
          {books.status === 'loading' ? (
            <p role="status" className="text-on-surface-variant">
              <Trans>Loading…</Trans>
            </p>
          ) : null}
          {books.status === 'error' ? (
            <p role="alert" className="text-error">
              {books.message}
            </p>
          ) : null}
          {books.status === 'ready' && books.data.length === 0 ? (
            <div className="grid justify-items-center gap-2 rounded-xl bg-surface-low px-6 py-16 text-center">
              <p className="text-lg font-semibold">
                <Trans>No books yet</Trans>
              </p>
              <p className="max-w-md text-sm text-on-surface-variant">
                <Trans>Import an ebook to start. Studio splits it into chapters; then you choose a voice, narrate it and publish it.</Trans>
              </p>
            </div>
          ) : null}
          {showList ? (
            <>
              <div className="flex shrink-0 flex-wrap items-center gap-3">
                <label className="relative flex w-full max-w-sm items-center">
                  <Search size={16} aria-hidden="true" className="pointer-events-none absolute left-3 text-on-surface-variant" />
                  <input
                    type="search"
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                    placeholder={t`Search by title or author…`}
                    aria-label={t`Search by title or author`}
                    className="min-h-9 w-full rounded-lg border border-surface-high bg-surface-low pl-9 pr-3 text-sm text-on-surface placeholder:text-on-surface-variant/70 focus:border-accent focus:outline-none"
                  />
                </label>
                {seriesNames.length > 0 ? (
                  <>
                    <select
                      aria-label={t`Filter by series`}
                      value={activeSeries}
                      onChange={(e) => setSeriesFilter(e.target.value)}
                      className="min-h-9 rounded-lg border border-surface-high bg-surface-low px-3 text-sm text-on-surface focus:border-accent focus:outline-none"
                    >
                      <option value="">{t`All series`}</option>
                      {seriesNames.map((name) => (
                        <option key={name} value={name}>
                          {name}
                        </option>
                      ))}
                    </select>
                    <label className="flex items-center gap-2 text-sm text-on-surface-variant">
                      <input
                        type="checkbox"
                        checked={groupBySeries}
                        onChange={(e) => setGroupBySeries(e.target.checked)}
                        className="size-4 accent-accent"
                      />
                      <Trans>Group by series</Trans>
                    </label>
                  </>
                ) : null}
              </div>
              <BookList
                books={books.data}
                statuses={statuses}
                search={search}
                seriesFilter={activeSeries}
                groupBySeries={groupBySeries}
                onSelectSeries={setSeriesFilter}
                onDelete={setToDelete}
              />
            </>
          ) : null}
        </div>
      </div>
      {drop.over ? (
        <div className="pointer-events-none absolute inset-3 z-20 flex items-center justify-center rounded-2xl border-2 border-dashed border-primary bg-background/90">
          <p role="status" className="text-lg font-semibold">
            {busy ? <Trans>Importing…</Trans> : <Trans>Drop the file to import it</Trans>}
          </p>
        </div>
      ) : null}
      {toDelete ? (
        <ConfirmDialog title={<Trans>Delete this book?</Trans>} confirmLabel={<Trans>Delete</Trans>} onConfirm={confirmDelete} onCancel={() => setToDelete(null)}>
          <Trans>“{toDelete.title}” and its chapters will be removed from this computer. Hosting is not changed.</Trans>
        </ConfirmDialog>
      ) : null}
    </div>
  );
}
