import { Outlet } from 'react-router-dom';
import { Trans } from '@lingui/react/macro';
import type { UILocale } from '../i18n';
import { BottomNav } from './BottomNav';
import { LanguageSwitch } from './LanguageSwitch';

interface Props {
  locale: UILocale;
  onLocaleChange: (next: UILocale) => void;
}

/** Mobile-first Hosting layout: header, page content, bottom navigation. */
export function HostingShell({ locale, onLocaleChange }: Props) {
  return (
    <div className="mx-auto flex min-h-dvh max-w-3xl flex-col">
      <header className="flex items-center justify-between px-5 py-4">
        <h1 className="text-xl font-semibold">
          <Trans>Audiobook</Trans>
        </h1>
        <LanguageSwitch locale={locale} onChange={onLocaleChange} />
      </header>
      <main className="flex-1 px-5 pb-28">
        <Outlet />
      </main>
      <BottomNav />
    </div>
  );
}
