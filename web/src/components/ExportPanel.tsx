import { useState, useRef } from 'react';
import { Trans } from '@lingui/react/macro';
import { exportApi, type ExportWarning } from '../api/export';
import { useAsync } from '../hooks/useAsync';

interface Props {
  bookId: string;
  /** Changes when the Book or its narration changes, so the count and warnings are asked for again. */
  refreshKey: string;
  /** Saves what was typed, before the download. False stops it; the caller says why. */
  save?: () => Promise<boolean>;
}

function Warning({ w }: { w: ExportWarning }) {
  return (
    <li className="rounded-lg bg-surface-low p-3 text-sm text-on-surface-variant">
      {w.code === 'stale-audio' ? (
        <Trans>{w.count} chapters have audio older than their text. An EPUB has no audio, so this does not affect the file.</Trans>
      ) : (
        <Trans>The title contains "Created with"; it may be a leftover from a converter.</Trans>
      )}
    </li>
  );
}

/** Export tab: choose what goes in, see what to check, download the EPUB. Presentational over exportApi. */
export function ExportPanel({ bookId, refreshKey, save = async () => true }: Props) {
  const saved = useRef(false);
  const saving = useRef(false);
  const [includeExcluded, setIncludeExcluded] = useState(false);
  const report = useAsync(() => exportApi.check(bookId, includeExcluded), `export:${bookId}:${includeExcluded}:${refreshKey}`);
  // useAsync keeps the previous answer while a new one loads; only trust one that matches the checkbox.
  const ready = report.status === 'ready' && report.data.includeExcluded === includeExcluded;
  const count = ready ? report.data.chapters : 0;
  const link = 'inline-flex min-h-11 items-center justify-center rounded-full px-5 text-sm font-semibold';

  return (
    <section className="grid gap-4">
      <p className="text-sm text-on-surface-variant">
        <Trans>Export builds a new EPUB from the current text, details and cover. It does not change the book.</Trans>
      </p>
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" className="size-5" checked={includeExcluded} onChange={(e) => setIncludeExcluded(e.target.checked)} />
        <Trans>Include chapters excluded from narration</Trans>
      </label>
      {report.status === 'error' && !ready ? (
        <p role="alert" className="text-sm text-error">
          {report.message}
        </p>
      ) : ready ? (
        <>
          <p role="status" className="text-sm">
            <Trans>{count} chapters will be exported.</Trans>
          </p>
          {report.data.warnings.length > 0 ? (
            <ul className="grid gap-2">
              {report.data.warnings.map((w) => (
                <Warning key={w.code} w={w} />
              ))}
            </ul>
          ) : null}
        </>
      ) : (
        <p role="status" className="text-sm text-on-surface-variant">
          <Trans>Loading…</Trans>
        </p>
      )}
      {ready && count > 0 ? (
        <a
          href={exportApi.downloadUrl(bookId, includeExcluded)}
          download
          onClick={(e) => {
            if (saved.current) return;
            // The file must hold what was typed until this click.
            e.preventDefault();
            // A second click while the text is being saved starts no second download.
            if (saving.current) return;
            saving.current = true;
            const anchor = e.currentTarget;
            void save().then((ok) => {
              saving.current = false;
              if (!ok) return;
              saved.current = true;
              anchor.click();
              saved.current = false;
            });
          }}
          className={`${link} justify-self-start bg-accent text-on-primary`}
        >
          <Trans>Download EPUB</Trans>
        </a>
      ) : (
        <span aria-disabled="true" className={`${link} justify-self-start bg-surface-high opacity-40`}>
          <Trans>Download EPUB</Trans>
        </span>
      )}
    </section>
  );
}
