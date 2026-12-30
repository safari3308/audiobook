import { useState } from 'react';
import { Plural, Trans, useLingui } from '@lingui/react/macro';
import type { AdminBook, AdminStorage } from '../api/admin';
import type { AudioMoves } from '../hooks/useAudioMoves';
import { formatBytes } from '../lib/formatBytes';
import { ConfirmDialog } from './ConfirmDialog';
import { MoveReason } from './MoveReason';

interface Props {
  /** The chosen Books. */
  books: AdminBook[];
  storages: AdminStorage[];
  starting: boolean;
  refused: AudioMoves['refused'];
  /** Where the titles of refused Books are found. */
  titles: AdminBook[];
  onMove: (to: string) => void;
}

/** Where the audio of the chosen Books is to go, and the question that says what a move means. */
export function MoveForm({ books, storages, starting, refused, titles, onMove }: Props) {
  const { t } = useLingui();
  const [picked, setPicked] = useState('');
  const [asking, setAsking] = useState(false);
  const places = storages.filter((s) => s.configured && s.takesAudio !== false);
  const to = places.find((s) => s.name === picked) ?? places.find((s) => !s.main) ?? places[0];
  if (!to) return null;
  const count = books.length;
  const label = to.label;
  const audio = formatBytes(books.reduce((sum, b) => sum + b.audioBytes, 0), 1000);

  return (
    <div className="grid gap-3 rounded-xl bg-surface-low p-4 text-sm">
      <p className="text-on-surface-variant">
        <Trans>Choose books above to move their audio to another storage.</Trans>
      </p>
      <label className="grid gap-1">
        <span>
          <Trans>Move audio to</Trans>
        </span>
        <select value={to.name} onChange={(e) => setPicked(e.target.value)} className="min-h-11 w-full min-w-0 rounded-lg bg-surface-high px-3">
          {places.map((s) => (
            <option key={s.name} value={s.name}>
              {s.reachable ? s.label : t`${s.label} (cannot be reached now)`}
            </option>
          ))}
        </select>
      </label>
      <button
        type="button"
        disabled={count === 0 || starting}
        onClick={() => setAsking(true)}
        className="min-h-11 justify-self-start rounded-full bg-accent px-5 font-semibold text-on-primary disabled:opacity-50"
      >
        {starting ? <Trans>Asking…</Trans> : <Plural value={count} _0="Move audio" one="Move the audio of # book" other="Move the audio of # books" />}
      </button>
      {refused.length > 0 ? (
        <ul role="alert" className="grid gap-1 text-error">
          {refused.map((r, i) => (
            <li key={r.book ?? i} className="break-words">
              {r.book ? `${titles.find((b) => b.id === r.book)?.title ?? r.book}: ` : null}
              <MoveReason {...r} />
            </li>
          ))}
        </ul>
      ) : null}
      {asking ? (
        <ConfirmDialog
          title={t`Move the audio?`}
          confirmLabel={t`Move`}
          onCancel={() => setAsking(false)}
          onConfirm={() => {
            setAsking(false);
            onMove(to.name);
          }}
        >
          <Plural
            value={count}
            one={`The audio of # book (${audio}) moves to ${label}.`}
            other={`The audio of # books (${audio}) moves to ${label}.`}
          />{' '}
          <Trans>Listeners go on listening. The old audio is deleted 24 hours after a book has moved. A slow storage can take hours.</Trans>
        </ConfirmDialog>
      ) : null}
    </div>
  );
}
