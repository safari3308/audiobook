import { useState } from 'react';
import { signOut } from '../api/auth';
import { flushAll, resetSavers } from '../lib/saver';

/**
 * Signing out of Studio. What was typed is saved first; when it cannot be, the author is asked (`asking`)
 * before it is lost. `failed` says that the server could not be told.
 */
export function useSignOut() {
  const [asking, setAsking] = useState(false);
  const [failed, setFailed] = useState(false);
  const [busy, setBusy] = useState(false);

  async function leave() {
    setAsking(false);
    setFailed(false);
    try {
      await signOut();
    } catch {
      setFailed(true);
      setBusy(false);
      return;
    }
    // Given up above: the browser must not ask a second time.
    resetSavers();
    window.location.assign('/');
  }

  async function start() {
    if (busy) return;
    setBusy(true);
    if (await flushAll()) await leave();
    else setAsking(true);
  }

  function cancel() {
    setAsking(false);
    setBusy(false);
  }

  return { asking, failed, busy, start, leave, cancel };
}
