import type { RefObject } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { AdminStorage, AudioMove } from '../api/admin';
import type { AudioMoves } from '../hooks/useAudioMoves';
import { formatBytes } from '../lib/formatBytes';
import { MoveReason } from './MoveReason';
import { ProgressBar } from './ProgressBar';

interface Props extends AudioMoves {
  storages: AdminStorage[];
  /** Takes the focus when the button that had it goes away. */
  heading: RefObject<HTMLHeadingElement | null>;
}

/** The queue of moves with the progress of each, and Continue and Cancel. */
export function MoveList({ moves, storages, heading, failed, cancelling, resume, cancel }: Props) {
  if (moves === null) return null;
  return (
    <section className="grid gap-3">
      <h3 ref={heading} tabIndex={-1} className="font-semibold">
        <Trans>Audio moves</Trans>
      </h3>
      {failed ? (
        <p role="alert" className="text-sm text-error">
          <MoveReason {...failed} />
        </p>
      ) : null}
      {moves.length === 0 ? (
        <p className="rounded-xl bg-surface-low p-4 text-sm text-on-surface-variant">
          <Trans>No audio has been moved.</Trans>
        </p>
      ) : (
        <ul className="grid gap-3">
          {moves.map((move) => (
            <MoveRow
              key={move.id}
              move={move}
              storages={storages}
              cancelling={cancelling.includes(move.id)}
              onContinue={() => {
                heading.current?.focus();
                void resume(move.id);
              }}
              onCancel={() => {
                heading.current?.focus();
                void cancel(move.id);
              }}
            />
          ))}
        </ul>
      )}
    </section>
  );
}

interface RowProps {
  move: AudioMove;
  storages: AdminStorage[];
  cancelling: boolean;
  onContinue: () => void;
  onCancel: () => void;
}

function MoveRow({ move, storages, cancelling, onContinue, onCancel }: RowProps) {
  const { t } = useLingui();
  const { title, state, filesDone, filesTotal } = move;
  const labelOf = (name: string) =>
    storages.find((s) => s.name === name)?.label ??
    (name === 'main' ? storages.find((s) => s.main)?.label : undefined) ??
    name;
  const from = labelOf(move.from);
  const to = labelOf(move.to);
  const done = formatBytes(move.bytesDone, 1000);
  const total = formatBytes(move.bytesTotal, 1000);
  const open = state === 'queued' || state === 'copying' || state === 'stopped';
  // Hosting keeps the reason of a failed try until the next one gets somewhere.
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
  return (
    <li className="grid gap-2 rounded-xl bg-surface-low p-4 text-sm">
      <p className="min-w-0 break-words font-medium">{title}</p>
      <p className="break-words text-on-surface-variant">
        <Trans>
          From {from} to {to}
        </Trans>
      </p>
      {/* Only the state is announced, not each step of the progress. */}
      <p role="status">{stateText}</p>
      {state === 'copying' || state === 'stopped' ? (
        <>
          <ProgressBar value={move.bytesDone} max={move.bytesTotal} label={t`Progress of ${title}`} className="w-full" />
          <p className="text-on-surface-variant">
            <Trans>
              {filesDone} of {filesTotal} files, {done} of {total}
            </Trans>
          </p>
        </>
      ) : null}
      {move.error || move.errorCode ? (
        <p className={state === 'stopped' ? 'break-words text-error' : 'break-words text-on-surface-variant'}>
          <MoveReason error={move.error ?? ''} code={move.errorCode} storage={move.errorStorage} />
        </p>
      ) : null}
      {open ? (
        <div className="flex flex-wrap gap-2">
          {state === 'stopped' ? (
            <button type="button" disabled={cancelling} onClick={onContinue} aria-label={t`Continue the move of ${title}`} className="min-h-11 rounded-full bg-surface-high px-5 disabled:opacity-50">
              <Trans>Continue</Trans>
            </button>
          ) : null}
          <button type="button" disabled={cancelling} onClick={onCancel} aria-label={t`Cancel the move of ${title}`} className="min-h-11 rounded-full bg-surface-high px-5 text-error disabled:opacity-50">
            <Trans>Cancel move</Trans>
          </button>
        </div>
      ) : null}
    </li>
  );
}
