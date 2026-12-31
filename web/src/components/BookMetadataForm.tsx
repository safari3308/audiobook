import { useEffect, useState, type FormEvent } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import { useRoleNames } from '../hooks/useRoleNames';
import { CONTRIBUTOR_ROLES, type BookDetail, type Contributor, type ContributorRole, type MetadataInput } from '../api/books';
import { normalizeSeriesName, parseSeriesIndex } from '../lib/series';

interface Props {
  book: BookDetail;
  saving: boolean;
  onSave: (meta: MetadataInput) => void;
  /** Hears whether the form differs from the saved Book. Keep it stable. */
  onDirtyChange?: (dirty: boolean) => void;
}

const MAX_CONTRIBUTORS = 20;

/** The values as the server keeps them (it trims), so a stray space is not an unsaved change. */
const fingerprint = (m: MetadataInput) => {
  const series = normalizeSeriesName(m.series);
  const seriesIndex = series ? m.seriesIndex ?? 0 : 0;
  return JSON.stringify([
    m.title.trim(),
    m.author.trim(),
    m.language,
    series,
    seriesIndex,
    (m.contributors ?? []).map((c) => [c.name.trim(), c.role]),
    (m.credits ?? '').trim(),
  ]);
};

export function BookMetadataForm({ book, saving, onSave, onDirtyChange }: Props) {
  const { t } = useLingui();
  const [title, setTitle] = useState(book.title);
  const [author, setAuthor] = useState(book.author);
  const [language, setLanguage] = useState<string>(book.language);
  const [series, setSeries] = useState(book.series ?? '');
  const [seriesIndex, setSeriesIndex] = useState(book.seriesIndex ? String(book.seriesIndex) : '');
  const [contributors, setContributors] = useState<Contributor[]>(book.contributors ?? []);
  const [credits, setCredits] = useState(book.credits ?? '');

  const roleLabel = useRoleNames();

  const parsedOrder = parseSeriesIndex(seriesIndex);
  const cleanSeries = normalizeSeriesName(series);
  // A row left without a name is dropped rather than rejected; empty series normalizes order to 0.
  const values: MetadataInput = {
    title,
    author,
    language,
    series: cleanSeries,
    seriesIndex: cleanSeries ? parsedOrder.value : 0,
    contributors: contributors.filter((c) => c.name.trim() !== ''),
    credits,
  };
  const dirty =
    fingerprint(values) !==
    fingerprint({ ...book, series: book.series ?? '', seriesIndex: book.seriesIndex ?? 0, contributors: book.contributors ?? [], credits: book.credits ?? '' });
  useEffect(() => {
    onDirtyChange?.(dirty);
  }, [dirty, onDirtyChange]);

  function change(i: number, patch: Partial<Contributor>) {
    setContributors((list) => list.map((c, k) => (k === i ? { ...c, ...patch } : c)));
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!parsedOrder.valid) return;
    onSave(values);
  }

  const field = 'mt-1 min-h-11 w-full rounded-xl bg-surface-high px-3';
  return (
    <form onSubmit={submit} className="grid gap-4 rounded-2xl bg-surface-low p-4">
      <label className="text-sm">
        <Trans>Title</Trans>
        <input aria-label={t`Title`} value={title} onChange={(e) => setTitle(e.target.value)} required className={field} />
      </label>
      <label className="text-sm">
        <Trans>Author</Trans>
        <input aria-label={t`Author`} value={author} onChange={(e) => setAuthor(e.target.value)} className={field} />
      </label>
      <label className="text-sm">
        <Trans>Language</Trans>
        <select aria-label={t`Language`} value={language} onChange={(e) => setLanguage(e.target.value)} className={field}>
          <option value="vi">Tiếng Việt</option>
          <option value="en">English</option>
        </select>
      </label>

      <div className="grid grid-cols-[minmax(0,1fr)_7rem] gap-3">
        <label className="text-sm">
          <Trans>Series</Trans>
          <input
            aria-label={t`Series`}
            value={series}
            maxLength={200}
            onChange={(e) => setSeries(e.target.value)}
            className={field}
          />
        </label>
        <label className="text-sm">
          <Trans>Order (#)</Trans>
          <input
            aria-label={t`Order (#)`}
            inputMode="decimal"
            value={seriesIndex}
            onChange={(e) => setSeriesIndex(e.target.value)}
            placeholder="1"
            className={field}
          />
        </label>
      </div>
      {!parsedOrder.valid ? (
        <p role="alert" className="-mt-2 text-xs text-error">
          <Trans>Order must be a non-negative number.</Trans>
        </p>
      ) : null}

      <fieldset className="grid gap-2">
        <legend className="text-sm">
          <Trans>Contributors</Trans>
        </legend>
        {contributors.map((c, i) => (
          <div key={i} className="grid grid-cols-[1fr_auto_auto] items-center gap-2">
            <input
              aria-label={t`Contributor name ${i + 1}`}
              value={c.name}
              maxLength={200}
              onChange={(e) => change(i, { name: e.target.value })}
              className="min-h-10 min-w-0 rounded-xl bg-surface-high px-3 text-sm"
            />
            <select
              aria-label={t`Contributor role ${i + 1}`}
              value={c.role}
              onChange={(e) => change(i, { role: e.target.value as ContributorRole })}
              className="min-h-10 rounded-xl bg-surface-high px-2 text-sm"
            >
              {CONTRIBUTOR_ROLES.map((r) => (
                <option key={r} value={r}>
                  {roleLabel[r]}
                </option>
              ))}
            </select>
            <button
              type="button"
              aria-label={t`Remove contributor ${i + 1}`}
              onClick={() => setContributors((list) => list.filter((_, k) => k !== i))}
              className="min-h-10 rounded-lg px-2 text-sm text-error"
            >
              ✕
            </button>
          </div>
        ))}
        <button
          type="button"
          disabled={contributors.length >= MAX_CONTRIBUTORS}
          onClick={() => setContributors((list) => [...list, { name: '', role: 'trl' }])}
          className="min-h-9 justify-self-start rounded-lg bg-surface-high px-3 text-sm disabled:opacity-40"
        >
          <Trans>Add contributor</Trans>
        </button>
      </fieldset>

      <label className="text-sm">
        <Trans>Credits</Trans>
        <textarea
          aria-label={t`Credits`}
          value={credits}
          maxLength={4000}
          rows={4}
          onChange={(e) => setCredits(e.target.value)}
          className="mt-1 w-full rounded-xl bg-surface-high px-3 py-2 text-sm"
        />
        <span className="text-xs text-on-surface-variant">
          <Trans>Anything that is not a person with a role: the converter, the source link, the licence.</Trans>
        </span>
      </label>

      <button type="submit" disabled={saving || !parsedOrder.valid} className="min-h-11 justify-self-start rounded-full bg-accent px-5 text-sm font-semibold text-on-primary disabled:opacity-50">
        <Trans>Save</Trans>
      </button>
    </form>
  );
}
