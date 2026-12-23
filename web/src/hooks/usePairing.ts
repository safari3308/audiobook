import { useState } from 'react';
import { pairingApi, PairingError, type ConnectFailure } from '../api/pairing';
import { useAsync } from './useAsync';

const failureOf = (err: unknown): ConnectFailure => (err instanceof PairingError ? err.code : 'failed');

/** Whether Studio is connected to a Hosting. A failed load has the failure's code as its message. */
export function usePairingState() {
  return useAsync(pairingApi.state, 'publish-pairing', { keep: true });
}

/** Connects Studio with a Pairing Code, and says why that did not happen. */
export function useConnect(onConnected: () => void) {
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<ConnectFailure | null>(null);

  async function connect(input: { address: string; code: string; name: string }) {
    setBusy(true);
    setFailure(null);
    try {
      await pairingApi.connect(input);
      onConnected();
    } catch (err) {
      setFailure(failureOf(err));
    } finally {
      setBusy(false);
    }
  }

  return { busy, failure, connect };
}

/** Gives the connection up, and says why that did not happen. */
export function useDisconnect(onDisconnected: (revoked: boolean) => void) {
  const [failure, setFailure] = useState<ConnectFailure | null>(null);

  async function disconnect() {
    setFailure(null);
    try {
      onDisconnected((await pairingApi.disconnect()).revoked);
    } catch (err) {
      setFailure(failureOf(err));
    }
  }

  return { failure, disconnect };
}
