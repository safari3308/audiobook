import { Trans } from '@lingui/react/macro';
import { loginUrl } from '../api/auth';
import { useSession } from '../lib/session';

/**
 * Says that the session ended. It takes its own strip above the page, so that it hides nothing, and signing in
 * happens in another tab, so that nothing typed is lost.
 */
export function SessionNotice() {
  const { ended } = useSession();
  if (!ended) return null;
  return (
    <div role="alert" className="flex shrink-0 items-center justify-center gap-4 border-b border-surface-highest bg-surface-high px-4 py-2 text-sm">
      <p>
        <Trans>Your session has ended. What you typed stays on this page and is saved once you sign in again. Keep this tab open.</Trans>
      </p>
      <a href={loginUrl} target="_blank" rel="noopener" className="flex min-h-10 shrink-0 items-center rounded-full bg-accent px-4 font-semibold text-on-primary">
        <Trans>Sign in again</Trans>
      </a>
    </div>
  );
}
