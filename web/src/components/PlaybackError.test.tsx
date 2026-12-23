import { render, screen } from '@testing-library/react';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import { describe, expect, it } from 'vitest';
import { PlaybackError } from './PlaybackError';
import type { PlaybackFailure } from '../lib/audioFallback';

const shown = (failure: PlaybackFailure | null) => {
  const view = render(<I18nProvider i18n={i18n}><PlaybackError failure={failure} /></I18nProvider>);
  const text = screen.getByRole('alert').textContent!.replace('The audio could not be played.', '');
  view.unmount();
  return text;
};

describe('PlaybackError', () => {
  it('names the source and the reason in one line', () => {
    expect(shown(null)).toBe('');
    expect(shown({ from: 'network', code: 4, message: 'Unsupported source type' })).toBe('Network: media error 4 · Unsupported source type');
    expect(shown({ from: 'download', name: 'NotSupportedError' })).toBe('Download: NotSupportedError');
    expect(shown({ from: 'fallback', name: 'AudioFetchError', status: 403, message: '' })).toBe('Second try: HTTP 403');
    expect(shown({ from: 'fallback', name: 'TypeError', message: 'Load failed', firstCode: 4 })).toBe('Second try: TypeError · Load failed · after media error 4');
    expect(shown({ from: 'network' })).toBe('Network');
  });

  it('never shows a URL', () => {
    for (const message of ['failed https://store.example/blobs/ab?X-Amz-Signature=s3cr3t', 'blob:https://x.example/1', 'GET /blobs/ab?X-Amz-Signature=s3cr3t', 'at store.example/blobs?sig=s3cr3t']) {
      const line = shown({ from: 'network', message });
      expect(line).not.toMatch(/s3cr3t|example/);
    }
    expect(shown({ from: 'network', message: 'x'.repeat(500) }).length).toBeLessThan(140);
  });
});
