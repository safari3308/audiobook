import { Trans } from '@lingui/react/macro';
import { loginUrl } from '../api/auth';

interface Props {
  status: 'loading' | 'signed-out' | 'unavailable';
}

/** Shared Hosting sign-in gate message for loading, signed-out and unconfigured states. */
export function AuthGate({ status }: Props) {
  if (status === 'loading') {
    return (
      <p role="status" className="text-on-surface-variant">
        <Trans>Loading…</Trans>
      </p>
    );
  }
  if (status === 'signed-out') {
    return (
      <div className="grid gap-4 rounded-2xl bg-surface-low p-5">
        <p>
          <Trans>Sign in to open the library.</Trans>
        </p>
        <a
          href={loginUrl}
          className="inline-flex min-h-11 items-center justify-center rounded-full bg-accent px-5 font-semibold text-on-primary"
        >
          <Trans>Sign in</Trans>
        </a>
      </div>
    );
  }
  return (
    <p role="alert" className="rounded-2xl bg-surface-low p-4 text-on-surface-variant">
      <Trans>Sign-in is not set up yet, so the Library is closed.</Trans>
    </p>
  );
}
