import { i18n } from '@lingui/core';
import { messages as enMessages } from './locales/en/messages.po';
import { messages as viMessages } from './locales/vi/messages.po';

export type UILocale = 'en' | 'vi';

export const STORAGE_KEY = 'audiobook:ui-locale';

const catalogs: Record<UILocale, typeof enMessages> = {
  en: enMessages,
  vi: viMessages,
};

export function getInitialLocale(): UILocale {
  try {
    const saved = localStorage.getItem(STORAGE_KEY);
    if (saved === 'en' || saved === 'vi') {
      return saved;
    }
  } catch {
    // ignore storage errors
  }
  return 'en';
}

export function activateLocale(locale: UILocale): void {
  const safeLocale: UILocale = locale === 'vi' ? 'vi' : 'en';
  i18n.loadAndActivate({ locale: safeLocale, messages: catalogs[safeLocale] });
  if (typeof document !== 'undefined') {
    document.documentElement.lang = safeLocale;
  }
  try {
    localStorage.setItem(STORAGE_KEY, safeLocale);
  } catch {
    // ignore storage errors
  }
}

// Initialize before the first React render.
activateLocale(getInitialLocale());

export { i18n };
