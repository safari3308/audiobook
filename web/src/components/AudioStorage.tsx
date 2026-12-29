import { useId } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import { TriangleAlert } from 'lucide-react';
import type { PublishPlaces, StorageState } from '../api/publish';
import { freeBytes, mayNotFit, neededBytes, offersChoice, refusal, selectedStorage } from '../lib/audioStorage';
import { formatBytes } from '../lib/formatBytes';

// Hosting and its limits count 1 GB as 10^9 bytes.
const size = (bytes: number) => formatBytes(bytes, 1000);

interface Props {
  places: PublishPlaces;
  /** The name the author picked, or empty. */
  picked: string;
  onPick: (name: string) => void;
  disabled: boolean;
}

/** Where the audio of the Book goes: a choice before the first publish, one line after it. Presentational. */
export function AudioStorage({ places, picked, onPick, disabled }: Props) {
  const group = useId();
  if (!offersChoice(places)) {
    const held = places.storages.find((s) => s.name === places.audioStorage);
    if (places.storages.length < 2 || !places.audioStorage) return null;
    const name = held?.label ?? places.audioStorage;
    return (
      <div className="text-sm text-on-surface-variant">
        <p>
          <Trans>Audio storage: {name}</Trans>
        </p>
        {held && !held.reachable ? (
          <p className="text-error">
            <Trans>It cannot be reached or used right now.</Trans>
          </p>
        ) : null}
      </div>
    );
  }
  const selected = selectedStorage(places, picked)?.name;
  return (
    <fieldset className="grid gap-2 text-sm">
      <legend className="mb-2 font-medium">
        <Trans>Audio storage</Trans>
      </legend>
      {places.storages.map((storage) => {
        const why = refusal(places, storage);
        const id = `${group}-${storage.name}`;
        const needed = size(neededBytes(places, storage));
        const audio = size(places.audioBytes);
        return (
          <div key={storage.name} className="rounded-lg bg-surface-high px-3 py-2">
            <label className="flex min-h-8 items-center gap-2">
              <input
                type="radio"
                name={group}
                value={storage.name}
                checked={storage.name === selected}
                disabled={disabled || why !== null}
                onChange={() => onPick(storage.name)}
                aria-describedby={id}
                className="size-4 shrink-0 accent-accent"
              />
              <span className="min-w-0 break-words font-medium">{storage.label}</span>
            </label>
            <div id={id} className="pl-6 text-on-surface-variant">
              {storage.reachable ? <Space storage={storage} /> : null}
              {why === 'unreachable' ? (
                <p className="text-error">
                  <Trans>It cannot be reached or used right now.</Trans>
                </p>
              ) : why === 'too-large' ? (
                <p className="text-error">
                  <Trans>Too small: the audio of this Book is {audio}.</Trans>
                </p>
              ) : mayNotFit(places, storage) ? (
                <p className="flex gap-2 text-primary">
                  <TriangleAlert size={16} aria-hidden className="mt-0.5 shrink-0" />
                  <span>
                    <Trans>There may not be enough free space: this Book needs {needed}. Hosting checks before anything is uploaded.</Trans>
                  </span>
                </p>
              ) : null}
            </div>
          </div>
        );
      })}
    </fieldset>
  );
}

function Space({ storage }: { storage: StorageState }) {
  const { t } = useLingui();
  const limit = size(storage.limitBytes);
  if (storage.usedBytes === null) {
    return <p>{storage.limitBytes > 0 ? t`Used space is not known yet. Limit: ${limit}.` : t`Used space is not known yet. No limit.`}</p>;
  }
  const used = size(storage.usedBytes);
  const free = size(freeBytes(storage) ?? 0);
  return <p>{storage.limitBytes > 0 ? t`${used} used, ${free} free of ${limit}.` : t`${used} used. No limit.`}</p>;
}
