import { Trans } from '@lingui/react/macro';
import { loginUrl } from '../api/auth';
import { useSession } from '../lib/session';

/**
 * Says that the session ended. It lies over the page, which stays as it is, and signing in happens in another
 * tab, so that nothing typed is lost.
 */
export function SessionNotice() {
  const { ended } = useSession();
  if (!ended) return null;
  return (
    <div role="alert" className="fixed left-1/2 top-16 z-50 flex w-[640px] -translate-x-1/2 items-center gap-4 rounded-xl border border-surface-highest bg-surface-high p-4 text-sm shadow-2xl">
      <p>
        <Trans>Your session has ended. What you typed stays on this page and is saved once you sign in again. Keep this tab open.</Trans>
      </p>
      <a href={loginUrl} target="_blank" rel="noopener" className="flex min-h-10 shrink-0 items-center rounded-full bg-accent px-4 font-semibold text-on-primary">
        <Trans>Sign in again</Trans>
      </a>
    </div>
  );
}
