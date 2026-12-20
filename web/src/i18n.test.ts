import { beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '@lingui/core/macro';
import { activateLocale, getInitialLocale, i18n, STORAGE_KEY } from './i18n';

beforeEach(() => localStorage.clear());

describe('i18n', () => {
  it('defaults to English', () => {
    expect(getInitialLocale()).toBe('en');
  });

  it('reads a saved locale and ignores junk', () => {
    localStorage.setItem(STORAGE_KEY, 'vi');
    expect(getInitialLocale()).toBe('vi');
    localStorage.setItem(STORAGE_KEY, 'fr');
    expect(getInitialLocale()).toBe('en');
  });

  it('activates and persists a locale', () => {
    activateLocale('vi');
    expect(i18n.locale).toBe('vi');
    expect(document.documentElement.lang).toBe('vi');
    expect(localStorage.getItem(STORAGE_KEY)).toBe('vi');
    expect(i18n._(msg`Library`)).toBe('Thư viện');
  });

  it('falls back to English for an unsupported locale', () => {
    activateLocale('xx' as 'en');
    expect(i18n.locale).toBe('en');
  });

  it('survives unavailable storage', () => {
    const get = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('denied');
    });
    const set = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('denied');
    });
    expect(getInitialLocale()).toBe('en');
    expect(() => activateLocale('en')).not.toThrow();
    get.mockRestore();
    set.mockRestore();
  });
});
