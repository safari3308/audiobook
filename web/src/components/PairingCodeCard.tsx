import { useState } from 'react';
import { Trans } from '@lingui/react/macro';
import type { PairingCode } from '../hooks/useStudios';
import { formatClock } from '../lib/playback';

/** The Pairing Code with its time left and a Copy button, or what became of it. */
export function PairingCodeCard({ code }: { code: PairingCode }) {
  const [copied, setCopied] = useState<{ code: string; ok: boolean } | null>(null);
  const time = formatClock(code.secondsLeft);

  async function copy() {
    let ok = true;
    try {
      await navigator.clipboard.writeText(code.code);
    } catch {
      ok = false;
    }
    setCopied({ code: code.code, ok });
  }

  if (code.state !== 'active') {
    return (
      <p role="status" className="rounded-xl bg-surface-high p-3 text-sm">
        {code.state === 'used' ? (
          <Trans>A Studio is now connected. The code cannot be used again.</Trans>
        ) : code.state === 'expired' ? (
          <Trans>This code has expired. Create a new one.</Trans>
        ) : code.state === 'cancelled' ? (
          <Trans>Cancelled after wrong tries. Create a new code.</Trans>
        ) : code.state === 'gone' ? (
          <Trans>This code no longer works. Create a new one.</Trans>
        ) : (
          <Trans>A newer code was created, so this one no longer works.</Trans>
        )}
      </p>
    );
  }
  return (
    <div className="grid gap-2 rounded-xl bg-surface-high p-4 text-center">
      <p className="text-sm text-on-surface-variant">
        <Trans>Type this code in Studio:</Trans>
      </p>
      <p className="select-all font-mono text-3xl font-semibold tracking-widest">{code.code}</p>
      <p className="text-sm text-on-surface-variant">
        <Trans>Time left: {time}</Trans>
      </p>
      <button type="button" onClick={() => void copy()} className="min-h-11 rounded-full bg-surface-highest px-5 text-sm">
        <Trans>Copy code</Trans>
      </button>
      {copied?.code === code.code ? (
        <p role="status" className="text-sm text-on-surface-variant">
          {copied.ok ? <Trans>Copied.</Trans> : <Trans>Could not copy. Type the code instead.</Trans>}
        </p>
      ) : null}
    </div>
  );
}
