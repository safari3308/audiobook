import { LogOut } from 'lucide-react';
import { Trans, useLingui } from '@lingui/react/macro';
import { useSignOut } from '../hooks/useSignOut';
import { useSession } from '../lib/session';
import { ConfirmDialog } from './ConfirmDialog';
import { iconButton } from './Menu';

/** Sign out, in the Studio header. Nothing without sign-in. */
export function SignOutButton() {
  const { t } = useLingui();
  const { signIn } = useSession();
  const s = useSignOut();
  if (!signIn) return null;
  return (
    <>
      <button type="button" aria-label={t`Sign out`} title={t`Sign out`} aria-disabled={s.busy} onClick={() => void s.start()} className={iconButton}>
        <LogOut aria-hidden="true" className="size-5" />
      </button>
      {s.failed ? (
        <p role="alert" className="text-sm text-error">
          <Trans>Could not sign out. Try again.</Trans>
        </p>
      ) : null}
      {s.asking ? (
        <ConfirmDialog title={<Trans>Sign out without saving?</Trans>} confirmLabel={<Trans>Sign out</Trans>} onConfirm={() => void s.leave()} onCancel={s.cancel}>
          <Trans>Some text could not be saved. Signing out now loses it.</Trans>
        </ConfirmDialog>
      ) : null}
    </>
  );
}
