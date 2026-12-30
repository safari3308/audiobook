import { useCallback, useState } from 'react';
import { signOut as requestSignOut } from '../api/auth';
import { endListeningForSignOut } from '../lib/listeningSession';
import { clearLocalProgress } from '../lib/progress';

/** Saves listening progress, signs out of Hosting, and clears local progress on success. */
export function useHostingSignOut() {
  const [failed, setFailed] = useState(false);

  const signOut = useCallback(() => {
    setFailed(false);
    // The place is saved first: after the sign-out request it would be refused.
    void endListeningForSignOut()
      .then(requestSignOut)
      .then(
        () => {
          clearLocalProgress();
          window.location.assign('/');
        },
        () => setFailed(true),
      );
  }, []);

  return { signOut, failed };
}
