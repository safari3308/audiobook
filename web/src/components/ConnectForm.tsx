import { useEffect, useRef, useState, type FormEvent } from 'react';
import { Trans, useLingui } from '@lingui/react/macro';
import type { ConnectFailure, ConnectionState } from '../api/pairing';
import { useConnect } from '../hooks/usePairing';

interface Props {
  connection: ConnectionState;
  /** Takes the focus, for a form that appears because of what the author just did. */
  takeFocus?: boolean;
  onConnected: () => void;
}

const field = 'min-h-11 w-full rounded-lg bg-surface-high px-3 text-sm read-only:text-on-surface-variant';

/** The form that pairs Studio with a Hosting. */
export function ConnectForm({ connection, takeFocus, onConnected }: Props) {
  const { t } = useLingui();
  const [address, setAddress] = useState(connection.address);
  const [code, setCode] = useState('');
  const [name, setName] = useState(connection.name);
  const { busy, failure, connect } = useConnect(() => {
    setCode('');
    onConnected();
  });
  const first = useRef<HTMLInputElement>(null);
  const codeInput = useRef<HTMLInputElement>(null);
  const focus = useRef(takeFocus);

  useEffect(() => {
    if (focus.current) (connection.address ? codeInput : first).current?.focus();
  }, [connection.address]);

  function submit(e: FormEvent) {
    e.preventDefault();
    void connect({ address, code, name });
  }

  const messages: Record<ConnectFailure, string> = {
    'invalid-code': t`This code is not valid. Create a new one on Hosting.`,
    'bad-address': t`Enter the address of your Hosting. It must start with https://.`,
    'too-old': t`This Hosting is too old to connect. Update it first.`,
    'not-hosting': t`This address is not an audiobook Hosting. Check it.`,
    unreachable: t`Hosting cannot be reached. Check the address and the connection.`,
    redirected: t`This address sends visitors to another one. Enter that one.`,
    'bad-answer': t`Hosting did not answer as expected. Try again with a new code.`,
    publishing: t`A publish is running. Connect after it has finished.`,
    switching: t`Studio is already connecting. Try again in a moment.`,
    environment: t`The Hosting settings come from the environment.`,
    'loopback-only': t`To connect, open Studio on the computer it runs on, at 127.0.0.1.`,
    'not-saved': t`The settings could not be saved on this computer. Try again with a new code.`,
    failed: t`Could not connect. Try again.`,
  };

  return (
    <form className="grid gap-3" onSubmit={submit} aria-label={t`Connect to Hosting`}>
      <p className="text-sm text-on-surface-variant">
        <Trans>On your Hosting website, open Settings, then Admin, and press "Connect a Studio" to get a code.</Trans>
      </p>
      <label className="grid gap-1 text-sm">
        <Trans>Hosting address</Trans>
        <input
          ref={first}
          className={field}
          value={address}
          onChange={(e) => setAddress(e.target.value)}
          readOnly={connection.fixedAddress}
          required
          placeholder="https://books.example.com"
          autoCapitalize="none"
          spellCheck={false}
        />
        {connection.fixedAddress ? (
          <span className="text-xs text-on-surface-variant">
            <Trans>The address is set by AUDIOBOOK_PUBLISH_URL.</Trans>
          </span>
        ) : null}
      </label>
      <label className="grid gap-1 text-sm">
        <Trans>Code</Trans>
        <input
          ref={codeInput}
          className={`${field} font-mono uppercase tracking-widest`}
          value={code}
          onChange={(e) => setCode(e.target.value)}
          required
          placeholder="ABCD-EFGH"
          autoComplete="off"
          autoCapitalize="characters"
          spellCheck={false}
        />
      </label>
      <label className="grid gap-1 text-sm">
        <Trans>Name of this computer</Trans>
        <input className={field} value={name} onChange={(e) => setName(e.target.value)} required maxLength={80} />
      </label>
      {failure ? (
        <p role="alert" className="text-sm text-error">
          {messages[failure] ?? messages.failed}
        </p>
      ) : null}
      <button type="submit" disabled={busy} className="min-h-11 justify-self-start rounded-full bg-accent px-5 text-sm font-semibold text-on-primary disabled:opacity-50">
        {busy ? <Trans>Connecting…</Trans> : <Trans>Connect</Trans>}
      </button>
    </form>
  );
}
