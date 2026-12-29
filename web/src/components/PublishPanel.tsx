import { useCallback, useEffect, useState, useRef, type ReactNode } from 'react';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import { ApiError } from '../api/books';
import type { ConnectionState } from '../api/pairing';
import { formatBytes, publishApi, type LoseList, type PublishOptions, type PublishStatus } from '../api/publish';
import { useAsync } from '../hooks/useAsync';
import { useFrees } from '../hooks/useFrees';
import { usePublishReadiness } from '../hooks/usePublishReadiness';
import { usePublishStorages } from '../hooks/usePublishStorages';
import { offersChoice, refusal, selectedStorage } from '../lib/audioStorage';
import { useOnRevision } from '../hooks/useOnRevision';
import { useDisconnect, usePairingState } from '../hooks/usePairing';
import { usePublishStatus } from '../hooks/usePublish';
import { AudioStorage } from './AudioStorage';
import { ConfirmDialog } from './ConfirmDialog';
import { ConnectForm } from './ConnectForm';
import { LostChapters } from './LostChapters';
import { PublishSummary } from './PublishSummary';
import { RemovalFacts } from './RemovalFacts';
import { Menu } from './Menu';

/** Shows the Hosting target and lets the author publish, republish or unpublish the Book. */
export function PublishPanel({
  bookId,
  title = '',
  refreshKey = '',
  save = async () => true,
  onRunning,
  narrating = false,
}: {
  bookId: string;
  /** The Book's title, for the question before an Unpublish. */
  title?: string;
  /** Changes when narration or a Chapter text changes, so the status and the readiness are asked for again. */
  refreshKey?: string;
  /** Saves what was typed, before a publish. False stops it; the caller says why. */
  save?: () => Promise<boolean>;
  /** Told that a publish of the Book runs or has ended, for the commands it holds back. */
  onRunning?: (running: boolean) => void;
  /** A Narration Job runs, so what a publish would send changes under the panel. */
  narrating?: boolean;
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
      title={title}
      target={config.data.target}
      refreshKey={refreshKey}
      save={save}
      onRunning={onRunning}
      narrating={narrating}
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

/** The question's facts, with the space once Hosting has said it. */
function UnpublishFacts({ bookId, title }: { bookId: string; title: string }) {
  return <RemovalFacts title={title} frees={useFrees(bookId)} />;
}

function HostedAudio({ count }: { count: number }) {
  return (
    <Plural
      value={count}
      one="Hosting has audio of # chapter that this publish does not. Listeners would lose it."
      other="Hosting has audio of # chapters that this publish does not. Listeners would lose it."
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
  title: string;
  target: string;
  refreshKey: string;
  save: () => Promise<boolean>;
  onRunning?: (running: boolean) => void;
  narrating: boolean;
  /** Null until Studio has asked, or when it could not. */
  connection: ConnectionState | null;
  /** The author has just connected, so the focus was on the form that is gone. */
  connected: boolean;
  /** Asks again about the connection. */
  onAsk: () => void;
  onDisconnected: (revoked: boolean) => void;
}

function ConfiguredPanel({ bookId, title, target, refreshKey, save, onRunning, narrating, connection, connected, onAsk, onDisconnected }: Configured) {
  const { t } = useLingui();
  const status = usePublishStatus(bookId);
  useOnRevision(refreshKey, status.reload);
  const jobState = status.status === 'ready' ? (status.data.job?.state ?? '') : '';
  const jobRunning = status.status === 'ready' ? jobState === 'running' : null;
  useEffect(() => {
    if (jobRunning !== null) onRunning?.(jobRunning);
  }, [jobRunning, onRunning]);
  // null while checking or when the check failed. A failed check never blocks Publish: the server still
  // refuses a Book that is not ready. A click and a refusal ask again.
  const [again, setAgain] = useState(0);
  const ready = usePublishReadiness(bookId, `${refreshKey}:${jobState}`, again);
  // While a Narration Job runs, a Chapter may have got its audio since the check.
  const noAudio = ready !== null && !narrating && ready.readyText === 0;
  // Asked when the panel opens and after a publish or an unpublish, and again at each click.
  const storages = usePublishStorages(bookId, status.status === 'ready' ? `${jobState}:${status.data.publishedAt ?? ''}` : null);
  const chosen = storages.places && offersChoice(storages.places) ? selectedStorage(storages.places, storages.picked) : undefined;
  const unplaced = chosen !== undefined && storages.places !== null && refusal(storages.places, chosen) !== null;
  // A click sent nothing because what was on screen no longer holds.
  const [held, setHeld] = useState(false);
  // A click is on its way to the start of a job; nothing that it sends may change meanwhile.
  const [preparing, setPreparing] = useState(false);
  const unreachable = (storages.places?.storages.length ?? 0) > 1 && storages.places?.storages.some((s) => !s.reachable);
  // A refused Studio Token is said here before any job: ask about the connection, which offers to connect again.
  const { failure: storagesFailure } = storages;
  useEffect(() => {
    if (storagesFailure?.code === 'connection-refused') onAsk();
  }, [storagesFailure, onAsk]);
  const blocked = unplaced || (ready !== null && (ready.narratedText === 0 || noAudio || Boolean(ready.overLimit)));
  // The list the author is asked to confirm before a publish, as it was when they were asked.
  const [confirmText, setConfirmText] = useState<LoseList | null>(null);
  // What the author has decided in this publish, for the answers that follow.
  const decided = useRef<PublishOptions>({ overwrite: false });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ message: string; code?: string } | null>(null);
  const [confirmUnpublish, setConfirmUnpublish] = useState(false);
  // The job whose question is open: the one this visit started last, never an earlier one the page still holds.
  const [asked, setAsked] = useState<number | null>(null);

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

  /** Publishes the text as it is at the click, and asks first when Listeners would lose audio. */
  async function publish() {
    // A second click while the text is being saved starts nothing.
    if (saving.current) return;
    saving.current = true;
    cancelQuestion();
    setError(null);
    setHeld(false);
    setPreparing(true);
    try {
      if (!(await save())) return;
      // Asked now, after the save and whatever narration did meanwhile. Without an answer the server decides.
      const now = await publishApi.readiness(bookId).catch(() => null);
      setAgain((n) => n + 1);
      // The Book may have been unpublished on Hosting while the panel was open.
      status.reload();
      const places = await storages.ask();
      // Without the answer the audio could go where the author did not ask for it.
      if (!places) return;
      if (offersChoice(places)) {
        // Only what the author has seen is sent: a choice that has just appeared, or one that can no longer be
        // taken, is shown first.
        const target = chosen && places.storages.find((s) => s.name === chosen.name);
        if (!target || refusal(places, target)) {
          setHeld(true);
          return;
        }
        decided.current.audioStorage = target.name;
      }
      if (now?.lose?.count) setConfirmText(now.lose);
      else await start({});
    } finally {
      saving.current = false;
      setPreparing(false);
    }
  }

  /** Closes what is asked and forgets what was decided for it. */
  function cancelQuestion() {
    setAsked(null);
    setConfirmText(null);
    decided.current = { overwrite: false };
  }

  /** Publishes again with one more decision of the author. */
  async function decide(more: Partial<PublishOptions>) {
    if (saving.current) return;
    saving.current = true;
    // The question is answered; a refusal is said on the panel.
    setAsked(null);
    setConfirmText(null);
    setPreparing(true);
    try {
      if (await save()) await start(more);
    } finally {
      saving.current = false;
      setPreparing(false);
    }
  }

  async function start(more: Partial<PublishOptions>) {
    decided.current = { ...decided.current, ...more };
    await guard(async () => {
      const { job: id } = await publishApi.start(bookId, decided.current);
      setAsked(id);
      // Told at once: the status asked for next may fail.
      onRunning?.(true);
    });
  }

  async function guard(action: () => Promise<unknown>) {
    setBusy(true);
    setError(null);
    try {
      await action();
      status.reload();
    } catch (err) {
      setError({ message: err instanceof Error ? err.message : String(err), code: err instanceof ApiError ? err.code : undefined });
      setAgain((n) => n + 1);
      // The refusal may be that of the Studio Token.
      onAsk();
    } finally {
      setBusy(false);
    }
  }

  const info: PublishStatus | null = status.status === 'ready' ? status.data : null;
  const job = info?.job ?? null;
  const running = job?.state === 'running';
  const conflict = job?.state === 'conflict' && job.id === asked ? job : null;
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
      {ready ? <PublishSummary bookId={bookId} ready={ready} noAudio={noAudio} /> : null}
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

      {storages.places ? (
        <AudioStorage
          places={storages.places}
          picked={storages.picked}
          onPick={(name) => {
            setHeld(false);
            storages.pick(name);
          }}
          disabled={preparing || busy || running}
        />
      ) : null}
      {unreachable && !storages.failure ? (
        <button
          type="button"
          disabled={preparing || storages.asking}
          onClick={() => void storages.ask()}
          className="min-h-11 justify-self-start rounded-full bg-surface-high px-4 text-sm disabled:opacity-50"
        >
          <Trans>Check again</Trans>
        </button>
      ) : null}
      {held ? (
        <p role="alert" className="text-sm text-error">
          <Trans>Choose where the audio goes, then publish.</Trans>
        </p>
      ) : null}
      {preparing ? (
        <p role="status" className="text-sm text-on-surface-variant">
          <Trans>Asking Hosting before publishing…</Trans>
        </p>
      ) : null}
      {storages.failure ? (
        <div className="flex flex-wrap items-center gap-2">
          <p role="alert" className="text-sm text-error">
            <Trans>Could not ask Hosting where the audio can go.</Trans>
          </p>
          <button type="button" disabled={preparing || storages.asking} onClick={() => void storages.ask()} className="min-h-11 rounded-full bg-surface-high px-4 text-sm disabled:opacity-50">
            <Trans>Try again</Trans>
          </button>
        </div>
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
            disabled={preparing || busy || !info || blocked}
            onClick={() => void publish()}
            className="min-h-11 rounded-full bg-accent px-5 text-sm font-semibold text-on-primary disabled:opacity-50"
          >
            {published ? <Trans>Publish again</Trans> : <Trans>Publish</Trans>}
          </button>
        )}
        {published && !running ? (
          <button
            type="button"
            disabled={preparing || busy}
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
          ) : job.code === 'changed' ? (
            <Trans>The book changed while it was being published. Publish again.</Trans>
          ) : job.code === 'hosting-outdated' ? (
            <Trans>Hosting needs an update before it can accept this Book. Update Hosting, then publish again.</Trans>
          ) : job.code === 'storage-gone' ? (
            <Trans>Hosting no longer offers the chosen storage. Choose again, then publish.</Trans>
          ) : job.code === 'storage-full' ? (
            // Hosting's own words say which Storage, and how much is needed and free.
            <>
              <Trans>Not enough free space in the storage.</Trans> {job.error}
            </>
          ) : job.code === 'storage-unavailable' ? (
            <>
              <Trans>The storage cannot be used right now.</Trans> {job.error}
            </>
          ) : (
            job.error || t`Publishing failed.`
          )}
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-error">
          {error.code === 'confirm-text' ? (
            <Trans>The chapters that would lose their audio have changed. Publish again to check the list.</Trans>
          ) : error.code === 'changed' ? (
            <Trans>The book changed while it was being published. Publish again.</Trans>
          ) : (
            error.message
          )}
        </p>
      ) : null}

      {confirmText ? (
        <ConfirmDialog
          title={t`Publish without this audio?`}
          confirmLabel={t`Publish as text`}
          detail={<LostChapters lose={confirmText} />}
          onCancel={cancelQuestion}
          onConfirm={() => {
            void decide({ asText: confirmText.key });
          }}
        >
          <Plural
            value={confirmText.count}
            one="Listeners would lose the audio of # chapter, which is published as text for now."
            other="Listeners would lose the audio of # chapters, which are published as text for now."
          />
        </ConfirmDialog>
      ) : null}
      {conflict?.replace ? (
        <ConfirmDialog
          title={t`Replace the published book?`}
          confirmLabel={t`Replace`}
          detail={conflict.lose ? <LostChapters lose={conflict.lose} /> : null}
          onCancel={cancelQuestion}
          onConfirm={() => {
            void decide({ overwrite: true, hostedAsText: conflict.lose?.key });
          }}
        >
          <Trans>
            "{existingTitle}" is already published on {target}. Replacing it keeps the same address and
            updates the files that changed.
          </Trans>{' '}
          {conflict.lose ? <HostedAudio count={conflict.lose.count} /> : null}
        </ConfirmDialog>
      ) : conflict?.lose ? (
        <ConfirmDialog
          title={t`Publish without this audio?`}
          confirmLabel={t`Publish as text`}
          detail={<LostChapters lose={conflict.lose} />}
          onCancel={cancelQuestion}
          onConfirm={() => {
            void decide({ hostedAsText: conflict.lose?.key });
          }}
        >
          <HostedAudio count={conflict.lose.count} />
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
          <UnpublishFacts bookId={bookId} title={title} />
        </ConfirmDialog>
      ) : null}
    </section>
  );
}
