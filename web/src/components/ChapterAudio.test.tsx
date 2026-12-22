import { beforeEach, describe, expect, it, vi } from 'vitest';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import type { ChapterNarration } from '../api/narration';
import { ChapterAudio } from './ChapterAudio';

beforeEach(() => activateLocale('en'));

const ready: ChapterNarration = { id: 'c1', state: 'ready', parts: 2, durationSeconds: 65 };
const storage = { hasAudio: true, audioBytes: 2 * 1024 * 1024, cacheBytes: 3 * 1024 * 1024 };

function view(props: Partial<Parameters<typeof ChapterAudio>[0]> = {}) {
  const ui = (p: typeof props) => (
    <I18nProvider i18n={i18n}>
      <ChapterAudio bookId="b1" chapterId="c1" status={ready} storage={storage} onClear={async () => true} {...p} />
    </I18nProvider>
  );
  const r = render(ui(props));
  return { rerender: (p: typeof props) => r.rerender(ui(p)), container: r.container };
}

describe('ChapterAudio', () => {
  it('shows nothing for a chapter without audio or chunk files', () => {
    const { container } = view({ status: { id: 'c1', state: 'none', parts: 0, durationSeconds: 0 }, storage: undefined });
    expect(container.textContent).toBe('');
  });

  it('asks with the size, clears, and moves focus to the section that says what happened', async () => {
    const onClear = vi.fn(async () => true);
    const { rerender } = view({ onClear });
    await userEvent.click(screen.getByRole('button', { name: 'Clear audio' }));
    expect(screen.getByRole('alertdialog').textContent).toContain("Delete this chapter's audio and its chunk cache (about 5.0 MB)?");
    await userEvent.click(screen.getAllByRole('button', { name: 'Clear audio' })[1]);
    await waitFor(() => expect(onClear).toHaveBeenCalledTimes(1));
    // The parent reloads and the chapter has no audio any more.
    rerender({ onClear, status: { id: 'c1', state: 'none', parts: 0, durationSeconds: 0 }, storage: undefined });
    expect(await screen.findByText('Audio cleared. This chapter is not narrated.')).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByRole('region', { name: 'Audio' }));
    expect(screen.queryByRole('button', { name: 'Clear audio' })).toBeNull();
  });

  it('loads the new audio when the chapter is narrated again', () => {
    const { rerender, container } = view({ status: { ...ready, audioVersion: 'one' } });
    const src = () => [...container.querySelectorAll('audio')].map((a) => a.getAttribute('src'));
    const before = src();
    rerender({ status: { ...ready, audioVersion: 'two' } });
    expect(before).toEqual(['/api/studio/books/b1/chapters/c1/audio/1?v=one', '/api/studio/books/b1/chapters/c1/audio/2?v=one']);
    expect(src()).toEqual(['/api/studio/books/b1/chapters/c1/audio/1?v=two', '/api/studio/books/b1/chapters/c1/audio/2?v=two']);
  });

  it('keeps the audio when the clear fails', async () => {
    view({ onClear: async () => false });
    await userEvent.click(screen.getByRole('button', { name: 'Clear audio' }));
    await userEvent.click(screen.getAllByRole('button', { name: 'Clear audio' })[1]);
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());
    expect(screen.queryByText('Audio cleared. This chapter is not narrated.')).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Clear audio' }));
  });

  it('is offered for leftover chunk files with no audio, so a chapter can run clean', () => {
    view({ status: { id: 'c1', state: 'none', parts: 0, durationSeconds: 0 }, storage: { hasAudio: false, audioBytes: 0, cacheBytes: 4 * 1024 * 1024 } });
    expect(screen.getByText('An unfinished narration left about 4.0 MB of passage files.')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Clear audio' })).toBeTruthy();
  });

  it('cancels with Escape and is unavailable while a job runs', async () => {
    const onClear = vi.fn(async () => true);
    const { rerender } = view({ onClear });
    await userEvent.click(screen.getByRole('button', { name: 'Clear audio' }));
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Clear audio' }));
    rerender({ onClear, running: true });
    const button = screen.getByRole('button', { name: 'Clear audio' });
    expect(button.getAttribute('aria-disabled')).toBe('true');
    expect(button.getAttribute('aria-describedby')).toBe(screen.getByText('Narration is running').id);
    await userEvent.click(button);
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(onClear).not.toHaveBeenCalled();
  });

  it('says when the text or voice changed', () => {
    view({ status: { ...ready, state: 'stale' } });
    expect(screen.getByText('The text or voice changed after this audio was made.')).toBeTruthy();
  });
});
