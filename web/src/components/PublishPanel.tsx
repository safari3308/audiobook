import { useEffect, useState, useRef } from 'react';
import { Link } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { formatBytes, publishApi, type PublishStatus } from '../api/publish';
import { useAsync } from '../hooks/useAsync';
import { usePublishReadiness } from '../hooks/usePublishReadiness';
import { useOnRevision } from '../hooks/useOnRevision';
import { usePublishStatus } from '../hooks/usePublish';
import { ConfirmDialog } from './ConfirmDialog';

/** Shows the Hosting target and lets the author publish, republish or unpublish the Book. */
export function PublishPanel({
  bookId,
  refreshKey = '',
  save = async () => true,
  onRunning,
  revision = 0,
}: {
  bookId: string;
  /** Changes when narration changes, so readiness is asked for again. */
  refreshKey?: string;
  /** Saves what was typed, before a publish. False stops it; the caller says why. */
  save?: () => Promise<boolean>;
  /** Told that a publish of the Book runs or has ended, for the commands it holds back. */
  onRunning?: (running: boolean) => void;
  /** Counts the changes of Chapter texts, by commands and by saves, after which the status is asked for again. */
  revision?: number;
}) {
  const config = useAsync(publishApi.config, 'publish-config');
  if (config.status === 'loading') return null;
  if (config.status === 'error') {
    return (
      <p className="text-sm text-error">
        {config.message}
      </p>
    );
  }
  if (!config.data.configured) {
    return (
      <section className="grid gap-2 rounded-2xl bg-surface-low p-4" aria-label="Publish">
        <h3 className="font-semibold">
          <Trans>Publish</Trans>
        </h3>
        <p className="text-sm text-on-surface-variant">
          <Trans>
            No Hosting target is set. Start Studio with AUDIOBOOK_PUBLISH_URL and AUDIOBOOK_PUBLISH_TOKEN to publish books.
          </Trans>
        </p>
      </section>
    );
  }
  return <ConfiguredPanel bookId={bookId} target={config.data.target} refreshKey={refreshKey} save={save} onRunning={onRunning} revision={revision} />;
}

interface Configured {
  bookId: string;
  target: string;
  refreshKey: string;
  save: () => Promise<boolean>;
  onRunning?: (running: boolean) => void;
  revision: number;
}

function ConfiguredPanel({ bookId, target, refreshKey, save, onRunning, revision }: Configured) {
  const { t } = useLingui();
  const status = usePublishStatus(bookId);
  useOnRevision(revision, status.reload);
  const jobState = status.status === 'ready' ? (status.data.job?.state ?? '') : '';
  const jobRunning = status.status === 'ready' ? jobState === 'running' : null;
  useEffect(() => {
    if (jobRunning !== null) onRunning?.(jobRunning);
  }, [jobRunning, onRunning]);
  // null while checking or when the check failed. A failed check never blocks Publish: the server still
  // refuses a Book that is not ready.
  const ready = usePublishReadiness(bookId, `${refreshKey}:${jobState}`);
  const notReadyCount = ready ? ready.included - ready.ready : 0;
  const blocked = ready !== null && (notReadyCount > 0 || ready.included === 0 || Boolean(ready.overLimit));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [confirmUnpublish, setConfirmUnpublish] = useState(false);
  // The replace dialog opens only after this visit's own Publish click, never from a stale job.
  const [asked, setAsked] = useState(false);

  const saving = useRef(false);

  /** Publishes the text as it is at the click. */
  async function publish(replace: boolean) {
    // A second click while the text is being saved starts nothing.
    if (saving.current) return;
    saving.current = true;
    try {
      if (await save())
        await guard(async () => {
          await publishApi.start(bookId, replace);
          // Told at once: the status asked for next may fail.
          onRunning?.(true);
        });
    } finally {
      saving.current = false;
    }
  }

  async function guard(action: () => Promise<unknown>) {
    setBusy(true);
    setError('');
    try {
      await action();
      status.reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  const info: PublishStatus | null = status.status === 'ready' ? status.data : null;
  const job = info?.job ?? null;
  const running = job?.state === 'running';
  const conflict = job?.state === 'conflict' && asked ? job : null;
  const existingTitle = conflict?.existing?.title ?? '';
  const filesDone = job?.filesDone ?? 0;
  const filesTotal = job?.filesTotal ?? 0;
  const sent = job ? formatBytes(job.bytesDone) : '';
  const totalSize = job ? formatBytes(job.bytesTotal) : '';
  const published = info?.state === 'published' || info?.state === 'changed';

  return (
    <section className="grid gap-3 rounded-2xl bg-surface-low p-4" aria-label={t`Publish`}>
      <h3 className="font-semibold">
        <Trans>Publish</Trans>
      </h3>
      <p className="text-sm text-on-surface-variant">
        <Trans>Hosting: {target}</Trans>
      </p>

      {status.status === 'error' ? (
        <p role="alert" className="text-sm text-error">
          {status.message}
        </p>
      ) : null}
      {info?.publishedAt ? (
        <p className="text-sm text-on-surface-variant">
          <Trans>Last published {new Date(info.publishedAt).toLocaleString()}</Trans>
        </p>
      ) : null}
      {ready && ready.included > 0 && notReadyCount === 0 ? (
        <p role="status" className="text-sm">
          <Trans>All {ready.included} included chapters are narrated and ready.</Trans>
        </p>
      ) : null}
      {ready && ready.included === 0 ? (
        <p role="alert" className="rounded-lg bg-surface-high p-3 text-sm text-error">
          <Trans>No chapters are included. Include at least one chapter to publish.</Trans>
        </p>
      ) : null}
      {ready?.overLimit === 'files' ? (
        <p role="alert" className="rounded-lg bg-surface-high p-3 text-sm text-error">
          <Trans>
            This book needs at least {ready.files} files and Hosting accepts at most {ready.maxFiles}. Exclude chapters or split it into two books.
          </Trans>
        </p>
      ) : null}
      {ready?.overLimit === 'size' ? (
        <p role="alert" className="rounded-lg bg-surface-high p-3 text-sm text-error">
          <Trans>
            The chapter titles and file list of this book are over Hosting's size limit. Shorten long titles, exclude chapters or split it into two books.
          </Trans>
        </p>
      ) : null}
      {ready && notReadyCount > 0 ? (
        <div className="grid gap-2 rounded-lg bg-surface-high p-3 text-sm text-error">
          <p role="alert">
            <Trans>
              {notReadyCount} of {ready.included} included chapters have no up-to-date audio. Narrate them or exclude them before publishing.
            </Trans>
          </p>
          <ul className="grid max-h-40 gap-1 overflow-y-auto text-on-surface">
            {ready.notReady.map((c) => (
              <li key={c.id}>
                <Link to={`/books/${bookId}/chapters/${c.id}`} className="text-primary underline">
                  {c.title}
                </Link>
              </li>
            ))}
          </ul>
          {notReadyCount > ready.notReady.length ? (
            <p className="text-on-surface-variant">
              <Trans>and {notReadyCount - ready.notReady.length} more</Trans>
            </p>
          ) : null}
        </div>
      ) : null}
      {info?.state === 'none' ? (
        <p className="text-sm text-on-surface-variant">
          <Trans>Not published yet.</Trans>
        </p>
      ) : null}
      {info?.state === 'published' ? (
        <p className="text-sm text-on-surface-variant">
          <Trans>Published and up to date.</Trans>
        </p>
      ) : null}
      {info?.state === 'changed' ? (
        <p className="text-sm text-on-surface-variant">
          <Trans>Published, but this book changed since. Publish again to update it.</Trans>
        </p>
      ) : null}

      <div className="flex flex-wrap gap-2">
        {running ? (
          <button
            type="button"
            disabled={busy}
            onClick={() => guard(() => publishApi.cancel(bookId))}
            className="min-h-11 rounded-full px-4 text-sm text-error"
          >
            <Trans>Cancel publishing</Trans>
          </button>
        ) : (
          <button
            type="button"
            disabled={busy || !info || blocked}
            onClick={() => {
              setAsked(true);
              void publish(false);
            }}
            className="min-h-11 rounded-full bg-accent px-5 text-sm font-semibold text-on-primary disabled:opacity-50"
          >
            {published ? <Trans>Publish again</Trans> : <Trans>Publish</Trans>}
          </button>
        )}
        {published && !running ? (
          <button
            type="button"
            disabled={busy}
            onClick={() => setConfirmUnpublish(true)}
            className="min-h-11 rounded-full px-4 text-sm text-error disabled:opacity-50"
          >
            <Trans>Unpublish</Trans>
          </button>
        ) : null}
      </div>

      {running && job ? (
        <div role="status" className="grid gap-1 text-sm">
          <progress value={job.filesDone} max={Math.max(job.filesTotal, 1)} aria-label={t`Publish progress`} className="w-full" />
          <p className="text-on-surface-variant">
            <Trans>
              Uploading {filesDone} of {filesTotal} files ({sent} of {totalSize})
            </Trans>
          </p>
        </div>
      ) : null}
      {job?.state === 'done' ? (
        <p role="status" className="text-sm text-on-surface-variant">
          <Trans>Published. Only new or changed files were uploaded.</Trans>
        </p>
      ) : null}
      {job?.state === 'cancelled' ? (
        <p role="status" className="text-sm text-on-surface-variant">
          <Trans>Publishing cancelled. Uploaded files are kept for the next try.</Trans>
        </p>
      ) : null}
      {job?.state === 'failed' ? (
        <p role="alert" className="text-sm text-error">
          {job.code === 'hosting-outdated' ? (
            <Trans>Hosting needs an update before it can accept this Book's Contributors and Credits. Update Hosting, then publish again.</Trans>
          ) : (
            job.error || t`Publishing failed.`
          )}
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-error">
          {error}
        </p>
      ) : null}

      {conflict ? (
        <ConfirmDialog
          title={t`Replace the published book?`}
          confirmLabel={t`Replace`}
          onCancel={() => setAsked(false)}
          onConfirm={() => {
            void publish(true);
          }}
        >
          <Trans>
            "{existingTitle}" is already published on {target}. Replacing it keeps the same address and
            updates the files that changed.
          </Trans>
        </ConfirmDialog>
      ) : null}
      {confirmUnpublish ? (
        <ConfirmDialog
          title={t`Unpublish this book?`}
          confirmLabel={t`Unpublish`}
          onCancel={() => setConfirmUnpublish(false)}
          onConfirm={() => {
            setConfirmUnpublish(false);
            void guard(() => publishApi.unpublish(bookId));
          }}
        >
          <Trans>
            Readers on {target} will no longer see it. Your local copy and audio stay here.
          </Trans>
        </ConfirmDialog>
      ) : null}
    </section>
  );
}
