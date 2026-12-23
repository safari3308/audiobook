import { useEffect, useState } from 'react';
import { flushSync } from 'react-dom';
import { signOut } from '../api/auth';
import { flushAll, resetSavers, unsavedAnywhere } from '../lib/saver';
import { checkSession } from '../lib/session';

/**
 * Signing out of Studio. `guard` asks about other unsaved input first (Book details) and runs the sign-out when
 * the author gives it up. Then what was typed is saved; when it cannot be, the author is asked (`asking`)
 * before it is lost. While `working` the page must take no input. `failed` says that the server could not be
 * told, and then nothing is dropped.
 */
export function useSignOut(guard?: (then: () => void) => boolean) {
  const [step, setStep] = useState<'idle' | 'working' | 'asking'>('idle');
  const [failed, setFailed] = useState(false);

  // The browser's Back button may bring this page back as it was left, still signing out.
  useEffect(() => {
    const restored = (e: PageTransitionEvent) => {
      if (e.persisted) window.location.reload();
    };
    window.addEventListener('pageshow', restored);
    return () => window.removeEventListener('pageshow', restored);
  }, []);

  /** At once: no key may reach the page between choosing to sign out and it being closed to input. */
  const work = () =>
    flushSync(() => {
      setStep('working');
      setFailed(false);
    });

  async function leave(giveUp: boolean) {
    work();
    try {
      await signOut();
    } catch {
      setFailed(true);
      setStep('idle');
      return;
    }
    // Text that got in after the last save stays on the page, which asks to sign in again.
    if (!giveUp && unsavedAnywhere()) {
      setStep('idle');
      void checkSession();
      return;
    }
    // Nothing is left that could be saved, or the author gave it up: the browser must not ask.
    resetSavers();
    window.location.assign('/');
  }

  async function saveAndLeave() {
    work();
    if (await flushAll()) await leave(false);
    else setStep('asking');
  }

  function start() {
    if (step !== 'idle') return;
    setFailed(false);
    const go = () => void saveAndLeave();
    if (!guard?.(go)) go();
  }

  return { step, failed, start, confirm: () => void leave(true), cancel: () => setStep('idle') };
}
