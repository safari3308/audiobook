import { beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import type { NarrationStorage as Storage } from '../api/narration';
import { NarrationStorage } from './NarrationStorage';

beforeEach(() => activateLocale('en'));

const storage: Storage = { audioChapters: 3, audioBytes: 5 * 1024 * 1024, cacheBytes: Math.round(1.7 * 1024 ** 3), chapters: {} };

function view(over: Partial<Parameters<typeof NarrationStorage>[0]> = {}) {
  const props = { bookId: 'b1', storage, running: false, paused: false, busy: false, onClearAudio: vi.fn(async () => {}), onClearCache: vi.fn(async () => {}), ...over };
  render(
    <I18nProvider i18n={i18n}>
      <NarrationStorage {...props} />
    </I18nProvider>
  );
  return props;
}

const audioButton = () => screen.getByRole('button', { name: 'Clear audio' });
const cacheButton = () => screen.getByRole('button', { name: 'Clear chunk cache' });

describe('NarrationStorage', () => {
  it('shows the cache size and asks before clearing all audio, naming what goes', async () => {
    const props = view();
    expect(screen.getByText('Chunk cache: 1.7 GB')).toBeTruthy();
    await userEvent.click(audioButton());
    const dialog = screen.getByRole('alertdialog');
    expect(dialog.textContent).toContain('Delete audio for 3 chapters and the chunk cache (about 1.7 GB)? This cannot be undone and narrating again takes time.');
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Cancel' }));
    await userEvent.click(within(dialog).getByRole('button', { name: 'Clear audio' }));
    await waitFor(() => expect(props.onClearAudio).toHaveBeenCalledTimes(1));
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(document.activeElement).toBe(audioButton());
  });

  it('uses the singular for one chapter', async () => {
    view({ storage: { ...storage, audioChapters: 1 } });
    await userEvent.click(audioButton());
    expect(screen.getByRole('alertdialog').textContent).toContain('Delete audio for 1 chapter and the chunk cache');
  });

  it('cancels with the button or Escape and returns focus to the button that asked', async () => {
    const props = view();
    await userEvent.click(audioButton());
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(document.activeElement).toBe(audioButton());
    await userEvent.click(cacheButton());
    expect(screen.getByRole('alertdialog').textContent).toContain('Delete the chunk cache (about 1.7 GB)?');
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(document.activeElement).toBe(cacheButton());
    expect(props.onClearAudio).not.toHaveBeenCalled();
    expect(props.onClearCache).not.toHaveBeenCalled();
  });

  it('clears only the cache when asked to', async () => {
    const props = view();
    await userEvent.click(cacheButton());
    await userEvent.click(screen.getAllByRole('button', { name: 'Clear chunk cache' })[1]);
    await waitFor(() => expect(props.onClearCache).toHaveBeenCalledTimes(1));
    expect(props.onClearAudio).not.toHaveBeenCalled();
  });

  it('is unavailable while a job runs, with the reason in text', async () => {
    const props = view({ running: true });
    expect(audioButton().getAttribute('aria-disabled')).toBe('true');
    expect(cacheButton().getAttribute('aria-disabled')).toBe('true');
    expect(audioButton().getAttribute('aria-describedby')).toBe(screen.getByText('Pause narration to clear').id);
    await userEvent.click(audioButton());
    await userEvent.click(cacheButton());
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(props.onClearAudio).not.toHaveBeenCalled();
  });

  it('blocks Clear audio, but not the cache, while a job is paused', async () => {
    view({ paused: true });
    expect(audioButton().getAttribute('aria-disabled')).toBe('true');
    expect(screen.getByText('Narration is paused. Resume or narrate all first.')).toBeTruthy();
    expect(cacheButton().getAttribute('aria-disabled')).toBe('false');
  });

  it('says there is nothing to clear, and waits while sizes load', () => {
    view({ storage: { audioChapters: 0, audioBytes: 0, cacheBytes: 0, chapters: {} } });
    expect(audioButton().getAttribute('aria-disabled')).toBe('true');
    expect(cacheButton().getAttribute('aria-disabled')).toBe('true');
    expect(screen.getByText('Chunk cache: 0 B')).toBeTruthy();
  });

  it('is unavailable until the sizes are known', async () => {
    view({ storage: null });
    expect(screen.getByText('Chunk cache: unknown')).toBeTruthy();
    expect(audioButton().getAttribute('aria-disabled')).toBe('true');
    await userEvent.click(audioButton());
    expect(screen.queryByRole('alertdialog')).toBeNull();
  });

  it('closes the confirm even when the action fails', async () => {
    view({ onClearCache: vi.fn(async () => Promise.reject(new Error('x'))) });
    await userEvent.click(cacheButton());
    await userEvent.click(screen.getAllByRole('button', { name: 'Clear chunk cache' })[1]);
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());
  });
});
