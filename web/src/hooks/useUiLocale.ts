import { useCallback } from 'react';
import { useLingui } from '@lingui/react';
import { activateLocale, type UILocale } from '../i18n';

/** Current UI language and a setter that persists it. Re-renders on change via Lingui. */
export function useUiLocale(): { locale: UILocale; setLocale: (next: UILocale) => void } {
  const { i18n } = useLingui();
  const setLocale = useCallback((next: UILocale) => activateLocale(next), []);
  return { locale: i18n.locale === 'vi' ? 'vi' : 'en', setLocale };
}
