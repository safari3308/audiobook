import { useEffect, useRef } from 'react';
import { LogOut } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import { useSignOut } from '../hooks/useSignOut';
import { useSession } from '../lib/session';
import { BusyOverlay } from './BusyOverlay';
import { ConfirmDialog } from './ConfirmDialog';
import { iconButton } from './Menu';

interface Props {
  /** Asks about other unsaved input first; see `useSignOut`. */
  guard?: (then: () => void) => boolean;
}

/** Sign out, in the Studio header. Nothing without sign-in. */
export function SignOutButton({ guard }: Props) {
  const { t } = useLingui();
  const { signIn } = useSession();
  const s = useSignOut(guard);
  const button = useRef<HTMLButtonElement>(null);
  const busy = s.step !== 'idle';
  const wasBusy = useRef(false);
  useEffect(() => {
    if (wasBusy.current && !busy) button.current?.focus();
    wasBusy.current = busy;
  }, [busy]);
  if (!signIn) return null;
  return (
    <>
      <button type="button" aria-label={t`Sign out`} title={t`Sign out`} aria-disabled={busy} onClick={s.start} ref={button} className={iconButton}>
        <LogOut aria-hidden="true" className="size-5" />
      </button>
      {s.failed ? (
        <p role="alert" className="text-sm text-error">
          <Trans>Could not sign out. Try again.</Trans>
        </p>
      ) : null}
      {s.step === 'working' ? (
        <BusyOverlay>
          <Trans>Signing out…</Trans>
        </BusyOverlay>
      ) : null}
      {s.step === 'asking' ? (
        <ConfirmDialog title={<Trans>Sign out without saving?</Trans>} confirmLabel={<Trans>Sign out</Trans>} onConfirm={s.confirm} onCancel={s.cancel}>
          <Trans>Some text could not be saved. Signing out now loses it.</Trans>
        </ConfirmDialog>
      ) : null}
    </>
  );
}
