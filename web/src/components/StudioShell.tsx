import { NavLink, Outlet } from 'react-router-dom';
import { Trans, useLingui } from '@lingui/react/macro';
import { BookOpen } from 'lucide-react';
import type { UILocale } from '../i18n';
import { LanguageSwitch } from './LanguageSwitch';

interface Props {
  locale: UILocale;
  onLocaleChange: (next: UILocale) => void;
}

/** Studio layout: a fixed sidebar and a main area that fills the window. Desktop only (minimum width 1024 px). */
export function StudioShell({ locale, onLocaleChange }: Props) {
  const { t } = useLingui();
  return (
    <div className="flex h-dvh min-w-[1024px] bg-background">
      <aside className="flex w-48 shrink-0 flex-col border-r border-surface-high bg-surface-low px-3 py-4">
        <h1 className="px-3 pb-6 text-lg font-semibold">
          <Trans>Audiobook Studio</Trans>
        </h1>
        <nav aria-label={t`Studio`}>
          <NavLink
            to="/"
            end={false}
            className={({ isActive }) =>
              `flex min-h-9 items-center gap-3 rounded-lg px-3 text-sm ${isActive ? 'bg-surface-high font-semibold text-primary' : 'text-on-surface-variant'}`
            }
          >
            <BookOpen aria-hidden className="size-4" />
            <Trans>Books</Trans>
          </NavLink>
        </nav>
        <div className="mt-auto px-3">
          <LanguageSwitch locale={locale} onChange={onLocaleChange} />
        </div>
      </aside>
      <main className="min-w-0 flex-1 overflow-hidden">
        <Outlet />
      </main>
    </div>
  );
}
