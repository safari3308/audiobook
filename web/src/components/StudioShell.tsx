import { Outlet } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import type { UILocale } from '../i18n';
import { LanguageSwitch } from './LanguageSwitch';

interface Props {
  locale: UILocale;
  onLocaleChange: (next: UILocale) => void;
}

/** Studio layout: header and page content. Desktop first, no bottom navigation. */
export function StudioShell({ locale, onLocaleChange }: Props) {
  return (
    <div className="mx-auto flex min-h-dvh max-w-5xl flex-col">
      <header className="flex items-center justify-between border-b border-surface-high px-6 py-4">
        <h1 className="text-xl font-semibold">
          <Trans>Audiobook Studio</Trans>
        </h1>
        <LanguageSwitch locale={locale} onChange={onLocaleChange} />
      </header>
      <main className="flex-1 px-6 py-6">
        <Outlet />
      </main>
    </div>
  );
}
