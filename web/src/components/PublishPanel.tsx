import { useCallback, useEffect, useState, useRef, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import type { ConnectionState } from '../api/pairing';
import { formatBytes, publishApi, type PublishStatus } from '../api/publish';
import { useAsync } from '../hooks/useAsync';
import { usePublishReadiness } from '../hooks/usePublishReadiness';
import { useOnRevision } from '../hooks/useOnRevision';
import { useDisconnect, usePairingState } from '../hooks/usePairing';
import { usePublishStatus } from '../hooks/usePublish';
import { ConfirmDialog } from './ConfirmDialog';
import { ConnectForm } from './ConnectForm';
import { Menu } from './Menu';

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
  const config = useAsync(publishApi.config, 'publish-config', { keep: true });
  // Asked apart from the configuration: it may wait for Hosting, and the panel must not wait for it.
  const pairing = usePairingState();
  // Set by what the author does here, for the focus and for what is said afterwards.
  const [changed, setChanged] = useState<'connected' | 'disconnected' | 'kept' | null>(null);
  const { reload: reloadConfig } = config;
  const { reload: reloadPairing } = pairing;
  const reload = useCallback(() => {
    reloadConfig();
    reloadPairing();
  }, [reloadConfig, reloadPairing]);

  if (config.status === 'loading') return null;
  if (config.status === 'error') {
    return (
      <p className="text-sm text-error">
        {config.message}
      </p>
    );
  }
  const connection = pairing.status === 'ready' ? pairing.data : null;
  const form = (state: ConnectionState) => (
    <ConnectForm
      key={state.address}
      connection={state}
      takeFocus={changed === 'disconnected' || changed === 'kept'}
      onConnected={() => {
        setChanged('connected');
        reload();
      }}
    />
  );
  const kept =
    changed === 'kept' ? (
      <p role="alert" className="text-sm text-error">
        <Trans>Disconnected here, but Hosting did not answer. Also revoke this computer on the Admin page of Hosting.</Trans>
      </p>
    ) : null;

  if (connection?.state === 'refused') {
    return (
      <Section>
        <p role="alert" className="text-sm text-error">
          <Trans>Hosting no longer accepts this Studio. The connection expired or was revoked. Connect again.</Trans>
        </p>
        {form(connection)}
      </Section>
    );
  }
  if (!config.data.configured) {
    if (pairing.status === 'loading') return null;
    return (
      <Section>
        {kept}
        {connection?.state === 'not-connected' ? (
          form(connection)
        ) : pairing.status === 'error' ? (
          <div className="grid gap-2">
            <p role="alert" className="text-sm text-error">
              {pairing.message === 'loopback-only' ? (
                <Trans>To connect, open Studio on the computer it runs on, at 127.0.0.1.</Trans>
              ) : (
                <Trans>Could not check the connection to Hosting.</Trans>
              )}
            </p>
            <button type="button" onClick={reload} className="min-h-11 justify-self-start rounded-full bg-surface-high px-4 text-sm">
              <Trans>Try again</Trans>
            </button>
          </div>
        ) : (
          <p className="text-sm text-on-surface-variant">
            <Trans>
              No Hosting target is set. Start Studio with AUDIOBOOK_PUBLISH_URL and AUDIOBOOK_PUBLISH_TOKEN to publish books.
            </Trans>
          </p>
        )}
      </Section>
    );
  }
  return (
    <ConfiguredPanel
      key={config.data.target}
      bookId={bookId}
      target={config.data.target}
      refreshKey={refreshKey}
      save={save}
      onRunning={onRunning}
      revision={revision}
      connection={connection}
      connected={changed === 'connected'}
      onAsk={reload}
      onDisconnected={(revoked) => {
        setChanged(revoked ? 'disconnected' : 'kept');
        reload();
      }}
    />
  );
}

function Section({ children }: { children: ReactNode }) {
  const { t } = useLingui();
  return (
    <section className="grid gap-3 rounded-2xl bg-surface-low p-4" aria-label={t`Publish`}>
      <h3 className="font-semibold">
        <Trans>Publish</Trans>
      </h3>
      {children}
    </section>
  );
}

interface Configured {
  bookId: string;
  target: string;
  refreshKey: string;
  save: () => Promise<boolean>;
  onRunning?: (running: boolean) => void;
  revision: number;
  /** Null until Studio has asked, or when it could not. */
  connection: ConnectionState | null;
  /** The author has just connected, so the focus was on the form that is gone. */
  connected: boolean;
  /** Asks again about the connection. */
  onAsk: () => void;
  onDisconnected: (revoked: boolean) => void;
}

function ConfiguredPanel({ bookId, target, refreshKey, save, onRunning, revision, connection, connected, onAsk, onDisconnected }: Configured) {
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
  const blocked = ready !== null && (notReadyCount > 0 || ready.narratedText === 0 || Boolean(ready.overLimit));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [confirmUnpublish, setConfirmUnpublish] = useState(false);
  // The replace dialog opens only after this visit's own Publish click, never from a stale job.
  const [asked, setAsked] = useState(false);

  const [confirmDisconnect, setConfirmDisconnect] = useState(false);
  const { failure: disconnectFailure, disconnect } = useDisconnect((revoked) => {
    onRunning?.(false);
    onDisconnected(revoked);
  });
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (connected) heading.current?.focus();
  }, [connected]);
  const jobCode = status.status === 'ready' ? (status.data.job?.code ?? '') : '';
  useEffect(() => {
    if (jobCode === 'connection-refused') onAsk();
  }, [jobCode, onAsk]);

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
      // The refusal may be that of the Studio Token.
      onAsk();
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
  const paired = connection?.state === 'connected' || connection?.state === 'unreachable' || connection?.state === 'too-old';

  return (
    <section className="grid gap-3 rounded-2xl bg-surface-low p-4" aria-label={t`Publish`}>
      <div className="flex items-center justify-between gap-2">
        <h3 ref={heading} tabIndex={-1} className="font-semibold">
          <Trans>Publish</Trans>
        </h3>
        {paired ? (
          <Menu
            label={t`Hosting connection`}
            actions={() => [{ id: 'disconnect', label: t`Disconnect`, danger: true, reason: running ? t`A publish is running.` : undefined, onSelect: () => setConfirmDisconnect(true) }]}
          />
        ) : null}
      </div>
      <p className="text-sm text-on-surface-variant">
        <Trans>Hosting: {target}</Trans>
      </p>
      {connection?.state === 'environment' ? (
        <p className="text-sm text-on-surface-variant">
          <Trans>The Hosting settings come from the environment.</Trans>
        </p>
      ) : null}
      {connection?.state === 'too-old' ? (
        <p role="alert" className="text-sm text-error">
          <Trans>This Hosting is too old to connect. Update it first.</Trans>
        </p>
      ) : null}
      {connection?.state === 'unreachable' ? (
        <div className="flex flex-wrap items-center gap-2">
          <p role="alert" className="text-sm text-error">
            <Trans>Hosting cannot be reached right now.</Trans>
          </p>
          <button type="button" onClick={onAsk} className="min-h-11 rounded-full bg-surface-high px-4 text-sm">
            <Trans>Try again</Trans>
          </button>
        </div>
      ) : null}
      {disconnectFailure ? (
        <p role="alert" className="text-sm text-error">
          {disconnectFailure === 'publishing' ? (
            <Trans>A publish is running. Disconnect after it has finished.</Trans>
          ) : disconnectFailure === 'not-saved' ? (
            <Trans>The settings could not be saved on this computer. Studio is still connected.</Trans>
          ) : (
            <Trans>Could not disconnect. Try again.</Trans>
          )}
        </p>
      ) : null}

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
      {ready && ready.narratedText > 0 && notReadyCount === 0 ? (
        <p role="status" className="text-sm">
          <Plural value={ready.included} one="The # chapter set to Narrate is narrated and ready." other="All # chapters set to Narrate are narrated and ready." />
        </p>
      ) : null}
      {ready && ready.narratedText > 0 && ready.textOnly > 0 ? (
        <p role="status" className="text-sm">
          <Plural value={ready.textOnly} one="# chapter is published as text only." other="# chapters are published as text only." />
        </p>
      ) : null}
      {ready && ready.narratedText === 0 ? (
        <p role="alert" className="rounded-lg bg-surface-high p-3 text-sm text-error">
          <Trans>No chapter of the text is set to Narrate. Publishing needs at least one with audio.</Trans>
        </p>
      ) : null}
      {ready?.overLimit === 'files' ? (
        <p role="alert" className="rounded-lg bg-surface-high p-3 text-sm text-error">
          <Trans>
            This book needs at least {ready.files} files and Hosting accepts at most {ready.maxFiles}. Set chapters to Text only or Leave out, or split it into two books.
          </Trans>
        </p>
      ) : null}
      {ready?.overLimit === 'size' ? (
        <p role="alert" className="rounded-lg bg-surface-high p-3 text-sm text-error">
          <Trans>
            The chapter titles and file list of this book are over Hosting's size limit. Shorten long titles, set chapters to Leave out or split it into two books.
          </Trans>
        </p>
      ) : null}
      {ready && notReadyCount > 0 ? (
        <div className="grid gap-2 rounded-lg bg-surface-high p-3 text-sm text-error">
          <p role="alert">
            <Trans>
              {notReadyCount} of {ready.included} chapters set to Narrate have no up-to-date audio. Before publishing, narrate them or set them to Text only or Leave out.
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
          {job.code === 'connection-refused' ? (
            <Trans>Hosting no longer accepts this Studio. The connection expired or was revoked. Connect again.</Trans>
          ) : job.code === 'hosting-outdated' ? (
            <Trans>Hosting needs an update before it can accept this Book. Update Hosting, then publish again.</Trans>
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
      {confirmDisconnect ? (
        <ConfirmDialog
          title={t`Disconnect from Hosting?`}
          confirmLabel={t`Disconnect`}
          onCancel={() => setConfirmDisconnect(false)}
          onConfirm={() => {
            setConfirmDisconnect(false);
            void disconnect();
          }}
        >
          <Trans>Studio can no longer publish to {target} until you connect again with a new code. Published books stay.</Trans>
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
