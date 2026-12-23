import { Trans } from '@lingui/react/macro';
import { loginUrl } from '../api/auth';
import { LanguageSwitch } from '../components/LanguageSwitch';
import type { UILocale } from '../i18n';

interface Props {
  locale: UILocale;
  onLocaleChange: (next: UILocale) => void;
}

/** What a Studio with sign-in shows without a session. */
export function SignInPage({ locale, onLocaleChange }: Props) {
  // Set by the server after a sign-in of an account that is not an Admin.
  const denied = new URLSearchParams(window.location.search).get('signin') === 'denied';
  return (
    <main className="grid min-h-dvh place-content-center justify-items-center gap-4 bg-background p-6 text-center">
      <h1 className="text-2xl font-semibold">
        <Trans>Audiobook Studio</Trans>
      </h1>
      {denied ? (
        <p role="alert" className="max-w-md text-error">
          <Trans>This account has no access to Studio.</Trans>
        </p>
      ) : (
        <p className="max-w-md text-on-surface-variant">
          <Trans>Sign in to open your Books.</Trans>
        </p>
      )}
      <a href={loginUrl} className="flex min-h-11 items-center rounded-full bg-accent px-6 text-sm font-semibold text-on-primary">
        {denied ? <Trans>Sign in with another account</Trans> : <Trans>Sign in</Trans>}
      </a>
      <LanguageSwitch locale={locale} onChange={onLocaleChange} />
    </main>
  );
}
