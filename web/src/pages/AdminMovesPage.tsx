import { useRef } from 'react';
import { Link } from 'react-router-dom';
import { ArrowRightLeft } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { AdminStorage, AudioMove } from '../api/admin';
import { useAdminContext } from '../components/adminContext';
import { AdminLoadError } from '../components/AdminLoadError';
import { MoveReason } from '../components/MoveReason';
import { ProgressBar } from '../components/ProgressBar';
import { isActive } from '../hooks/useAudioMoves';
import { storageLabelOf } from '../lib/adminBooks';
import { formatBytes } from '../lib/formatBytes';

/** Hosting Admin Moves page (`/admin/moves`, spec 040 FR-10). */
export function AdminMovesPage() {
  const { library, moves } = useAdminContext();
  const headingRef = useRef<HTMLHeadingElement>(null);

  // Loading and error guards come first so a failed or pending load never flashes the <= 1 Storage empty state.
  if (library.unanswered || (moves.enabled && moves.unanswered)) {
    return (
      <AdminLoadError
        onRetry={() => {
          void library.retry();
          void moves.reload();
        }}
      />
    );
  }

  if (library.storages === null) {
    return (
      <p role="status" className="text-sm text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }

  if (!moves.enabled) {
    return (
      <div className="grid justify-items-start gap-3 rounded-2xl border border-surface-high bg-surface-low p-6 text-sm">
        <div className="flex size-10 items-center justify-center rounded-full bg-surface-high text-primary">
          <ArrowRightLeft size={20} aria-hidden="true" />
        </div>
        <p className="text-base font-semibold text-on-surface">
          <Trans>Audio Moves need at least two configured Storages.</Trans>
        </p>
        <p className="max-w-xl text-on-surface-variant">
          <Trans>Add another Storage to move published Books' audio between Storages without interrupting Listeners.</Trans>
        </p>
        <Link
          to="/admin/storages"
          className="inline-flex min-h-11 items-center rounded-full bg-accent px-5 font-semibold text-on-primary hover:opacity-90"
        >
          <Trans>Go to Storages</Trans>
        </Link>
      </div>
    );
  }

  if (moves.moves === null) {
    return (
      <p role="status" className="text-sm text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }

  const storages = library.storages;
  const activeMoves = moves.moves.filter(isActive);
  const historyMoves = moves.moves.filter((m) => !isActive(m));

  const focusHeading = () => headingRef.current?.focus();

  return (
    <div className="grid gap-6">
      {moves.failed ? (
        <p role="alert" className="rounded-xl bg-surface-low p-3 text-sm text-error">
          <MoveReason {...moves.failed} />
        </p>
      ) : null}

      <section className="grid gap-3">
        <div className="flex items-center gap-2">
          <h3 ref={headingRef} tabIndex={-1} className="text-base font-semibold focus:outline-none">
            <Trans>Active moves</Trans>
          </h3>
          {activeMoves.length > 0 ? (
            <span className="rounded-full bg-accent px-2 py-0.5 text-xs font-semibold tabular-nums text-on-primary">
              {activeMoves.length}
            </span>
          ) : null}
        </div>
        {activeMoves.length === 0 ? (
          <p className="rounded-2xl bg-surface-low p-4 text-sm text-on-surface-variant">
            <Trans>No active moves.</Trans>
          </p>
        ) : (
          <ul className="grid gap-3">
            {activeMoves.map((move) => (
              <MoveCard
                key={move.id}
                move={move}
                storages={storages}
                cancelling={moves.cancelling.includes(move.id)}
                onContinue={() => {
                  focusHeading();
                  void moves.resume(move.id);
                }}
                onCancel={() => {
                  focusHeading();
                  void moves.cancel(move.id);
                }}
              />
            ))}
          </ul>
        )}
      </section>

      <section className="grid gap-3">
        <h3 className="text-base font-semibold">
          <Trans>Stopped & History</Trans>
        </h3>
        {historyMoves.length === 0 ? (
          <p className="rounded-2xl bg-surface-low p-4 text-sm text-on-surface-variant">
            <Trans>No audio has been moved.</Trans>
          </p>
        ) : (
          <ul className="grid gap-3">
            {historyMoves.map((move) => (
              <MoveCard
                key={move.id}
                move={move}
                storages={storages}
                cancelling={moves.cancelling.includes(move.id)}
                onContinue={() => {
                  focusHeading();
                  void moves.resume(move.id);
                }}
                onCancel={() => {
                  focusHeading();
                  void moves.cancel(move.id);
                }}
              />
            ))}
          </ul>
        )}
      </section>
    </div>
  );
}

function MoveCard({
  move,
  storages,
  cancelling,
  onContinue,
  onCancel,
}: {
  move: AudioMove;
  storages: AdminStorage[];
  cancelling: boolean;
  onContinue: () => void;
  onCancel: () => void;
}) {
  const { t } = useLingui();
  const { title, state, filesDone, filesTotal } = move;
  const from = storageLabelOf(storages, move.from);
  const to = storageLabelOf(storages, move.to);
  const done = formatBytes(move.bytesDone, 1000);
  const total = formatBytes(move.bytesTotal, 1000);
  const open = state === 'queued' || state === 'copying' || state === 'stopped';
  const waiting = state === 'copying' && Boolean(move.error || move.errorCode);

  const stateText = cancelling ? (
    <Trans>Cancelling…</Trans>
  ) : state === 'queued' ? (
    <Trans>Waiting for its turn.</Trans>
  ) : waiting ? (
    <Trans>Waiting to try again.</Trans>
  ) : state === 'copying' ? (
    <Trans>Copying.</Trans>
  ) : state === 'stopped' ? (
    <Trans>Stopped.</Trans>
  ) : state === 'done' ? (
    <Trans>Moved.</Trans>
  ) : (
    <Trans>Cancelled. The book stays where it was.</Trans>
  );

  const pillTone =
    state === 'stopped'
      ? 'bg-surface-highest text-error'
      : state === 'copying' || state === 'queued'
        ? 'bg-accent/20 text-primary'
        : 'bg-surface-high text-on-surface-variant';

  return (
    <li className="grid gap-3 rounded-2xl border border-surface-high bg-surface-low p-4 text-sm">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="min-w-0 break-words font-semibold text-on-surface">{title}</p>
          <p className="mt-0.5 break-words text-on-surface-variant">
            <Trans>
              From {from} to {to}
            </Trans>
          </p>
        </div>
        <span role="status" className={`shrink-0 rounded-full px-2.5 py-0.5 text-xs font-medium ${pillTone}`}>
          {stateText}
        </span>
      </div>

      {state === 'copying' || state === 'stopped' ? (
        <div className="grid gap-1.5">
          <ProgressBar
            value={move.bytesDone}
            max={move.bytesTotal}
            label={t`Progress of ${title}`}
            className="h-2 w-full"
          />
          <p className="tabular-nums text-xs text-on-surface-variant">
            <Trans>
              {filesDone} of {filesTotal} files, {done} of {total}
            </Trans>
          </p>
        </div>
      ) : null}

      {move.error || move.errorCode ? (
        <p className={state === 'stopped' ? 'break-words text-error' : 'break-words text-on-surface-variant'}>
          <MoveReason error={move.error ?? ''} code={move.errorCode} storage={move.errorStorage} />
        </p>
      ) : null}

      {open ? (
        <div className="flex flex-wrap gap-2">
          {state === 'stopped' ? (
            <button
              type="button"
              disabled={cancelling}
              onClick={onContinue}
              aria-label={t`Continue the move of ${title}`}
              className="min-h-11 rounded-full bg-surface-high px-5 font-medium text-on-surface hover:bg-surface-highest disabled:opacity-50"
            >
              <Trans>Continue</Trans>
            </button>
          ) : null}
          <button
            type="button"
            disabled={cancelling}
            onClick={onCancel}
            aria-label={t`Cancel the move of ${title}`}
            className="min-h-11 rounded-full bg-surface-high px-5 font-medium text-error hover:bg-surface-highest disabled:opacity-50"
          >
            <Trans>Cancel move</Trans>
          </button>
        </div>
      ) : null}
    </li>
  );
}
