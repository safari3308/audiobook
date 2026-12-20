import { i18n } from '@lingui/core';
import { cleanup } from '@testing-library/react';
import { afterEach, beforeAll } from 'vitest';

// Components use Lingui macros; activate the source locale once so they render plain English.
beforeAll(() => {
  i18n.loadAndActivate({ locale: 'en', messages: {} });
});

// Testing Library only auto-cleans when vitest globals are on, so do it explicitly.
afterEach(() => {
  cleanup();
});
