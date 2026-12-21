import { beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders } from '../test/helpers';
import { StatusBar } from './StatusBar';

beforeEach(() => activateLocale('en'));
const base = { studio: 'ready' as const, tts: 'reachable' as const, job: null, onShowNarration: () => {}, onPause: () => {}, problems: 0, onShowProblems: () => {}, shortcut: 'Cmd+J', panelOpen: true, onTogglePanel: () => {} };

describe('StatusBar', () => {
  it('shows Studio and TTS status and the platform key', () => {
    renderWithProviders(<StatusBar {...base} />);
    expect(screen.getByText('Studio ready')).toBeTruthy();
    expect(screen.getByText('TTS reachable')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Cmd+J panel' }).getAttribute('aria-pressed')).toBe('true');
    expect(screen.queryByText(/Narrating/)).toBeNull();
  });

  it('reports the other states', () => {
    renderWithProviders(<StatusBar {...base} studio="loading" tts="checking" />);
    expect(screen.getByText('Connecting to Studio…')).toBeTruthy();
    expect(screen.getByText('Checking TTS…')).toBeTruthy();
    cleanup();
    renderWithProviders(<StatusBar {...base} studio="error" tts="unreachable" />);
    expect(screen.getByText('Studio unavailable')).toBeTruthy();
    expect(screen.getByText('TTS not reachable')).toBeTruthy();
  });

  it('shows a running job and the problem count, which opens Problems', async () => {
    const onShowProblems = vi.fn();
    const onTogglePanel = vi.fn();
    renderWithProviders(<StatusBar {...base} job={{ done: 14, total: 2010 }} problems={1} onShowProblems={onShowProblems} onTogglePanel={onTogglePanel} panelOpen={false} />);
    expect(screen.getByText('Narrating 14 of 2010 chapters')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: '1 problem' }));
    expect(onShowProblems).toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: 'Cmd+J panel' }));
    expect(onTogglePanel).toHaveBeenCalled();
    expect(screen.getByRole('button', { name: 'Cmd+J panel' }).getAttribute('aria-pressed')).toBe('false');
  });

  it('pluralizes the problem count', () => {
    renderWithProviders(<StatusBar {...base} problems={3} />);
    expect(screen.getByRole('button', { name: '3 problems' })).toBeTruthy();
  });

  it('turns the running job into a button that opens Narration, with a Pause next to it', async () => {
    const onShowNarration = vi.fn();
    const onPause = vi.fn();
    renderWithProviders(<StatusBar {...base} job={{ done: 1, total: 3 }} onShowNarration={onShowNarration} onPause={onPause} />);
    await userEvent.click(screen.getByRole('button', { name: 'Narrating 1 of 3 chapters' }));
    expect(onShowNarration).toHaveBeenCalledTimes(1);
    await userEvent.click(screen.getByRole('button', { name: 'Pause narration' }));
    expect(onPause).toHaveBeenCalledTimes(1);
    // One announcer only: the panel's job line is the live region, not the status bar.
    expect(screen.getAllByRole('status').some((n) => n.textContent?.includes('Narrating 1 of 3'))).toBe(false);
  });

  it('disables Pause while the request is in flight and offers neither button without a job', () => {
    renderWithProviders(<StatusBar {...base} job={{ done: 1, total: 3 }} pausing />);
    expect((screen.getByRole('button', { name: 'Pause narration' }) as HTMLButtonElement).disabled).toBe(true);
    cleanup();
    renderWithProviders(<StatusBar {...base} />);
    expect(screen.queryByRole('button', { name: 'Pause narration' })).toBeNull();
  });
});
