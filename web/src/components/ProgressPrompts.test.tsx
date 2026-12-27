import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { PublishedManifest } from '../api/library';
import type { Place, Progress } from '../api/progress';
import { activateLocale } from '../i18n';
import { renderWithProviders } from '../test/helpers';
import { ConflictDialog, describePlace, ResumeBanner } from './ProgressPrompts';
import { TimerControls } from './TimerControls';

beforeEach(() => activateLocale('en'));

const part = (index: number, durationSeconds: number) => ({ index, audio: '', timing: '', durationSeconds, size: 1, firstSentence: '', lastSentence: '' });
const manifest = {
  id: 'aaaaaaaaaaaa', title: 'Book', author: 'A', language: 'vi', voice: 'v', publishedAt: '', durationSeconds: 100,
  chapters: [{ id: 'c1', title: 'Một', durationSeconds: 100, parts: [part(1, 60), part(2, 40)] }],
} as PublishedManifest;
const at = (part: number, offset: number): Place => ({ chapterId: 'c1', part, offset, sentenceIndex: 0 });

describe('describePlace', () => {
  it('names the chapter and the time', () => {
    expect(describePlace(manifest, at(2, 15))).toBe('Một, 1:15');
    expect(describePlace(manifest, { ...at(1, 5), chapterId: 'zzz' })).toBe('0:05');
  });
});

describe('ResumeBanner', () => {
  it('offers the last touched place first and then where audio stopped', async () => {
    const onResume = vi.fn();
    const onDismiss = vi.fn();
    renderWithProviders(<ResumeBanner manifest={manifest} offer={{ interaction: at(1, 10), stopped: at(2, 30) }} onResume={onResume} onDismiss={onDismiss} />);
    const buttons = screen.getAllByRole('button');
    expect(buttons[0].textContent).toContain('Where you last touched the app');
    expect(buttons[0].textContent).toContain('Một, 0:10');
    expect(buttons[1].textContent).toContain('Where the audio stopped');
    await userEvent.click(buttons[1]);
    expect(onResume).toHaveBeenCalledWith(at(2, 30));
    await userEvent.click(buttons[0]);
    expect(onResume).toHaveBeenCalledWith(at(1, 10));
    await userEvent.click(screen.getByRole('button', { name: 'Start from here instead' }));
    expect(onDismiss).toHaveBeenCalled();
  });

  it('shows one choice when both places are the same', () => {
    renderWithProviders(<ResumeBanner manifest={manifest} offer={{ interaction: at(1, 10), stopped: at(1, 12) }} onResume={() => {}} onDismiss={() => {}} />);
    expect(screen.getAllByRole('button')).toHaveLength(2);
    expect(screen.getByText('Continue where you left off')).toBeTruthy();
  });

  it('works with only a stopped place', () => {
    renderWithProviders(<ResumeBanner manifest={manifest} offer={{ stopped: at(1, 10) }} onResume={() => {}} onDismiss={() => {}} />);
    expect(screen.getByText('Where the audio stopped')).toBeTruthy();
  });
});

describe('ConflictDialog', () => {
  const current: Progress = { bookId: manifest.id, revision: 3, device: 'iPhone ab12', interaction: at(2, 15), updatedAt: '' };
  it('names the device and place and offers both choices', async () => {
    const onJump = vi.fn();
    const onKeep = vi.fn();
    renderWithProviders(<ConflictDialog manifest={manifest} current={current} onJump={onJump} onKeep={onKeep} />);
    expect(screen.getByRole('alertdialog').textContent).toContain('iPhone ab12 is at Một, 1:15.');
    await userEvent.click(screen.getByRole('button', { name: 'Jump there' }));
    await userEvent.click(screen.getByRole('button', { name: 'Keep my place' }));
    expect(onJump).toHaveBeenCalled();
    expect(onKeep).toHaveBeenCalled();
  });
  const far = {
    ...manifest,
    chapters: [{ ...manifest.chapters[0], durationSeconds: 1000, parts: [part(1, 1000)] }],
  };

  it('offers both places when they are more than 10 minutes apart', async () => {
    const onJump = vi.fn();
    const apart = { ...current, interaction: at(1, 10), stopped: at(1, 900) };
    renderWithProviders(<ConflictDialog manifest={far} current={apart} onJump={onJump} onKeep={() => {}} />);
    expect(screen.getByRole('alertdialog').textContent).toContain('iPhone ab12 has two places.');
    expect(screen.queryByRole('button', { name: 'Jump there' })).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: /Where you last touched the app.*0:10/ }));
    expect(onJump).toHaveBeenLastCalledWith(apart.interaction);
    await userEvent.click(screen.getByRole('button', { name: /Where the audio stopped.*15:00/ }));
    expect(onJump).toHaveBeenLastCalledWith(apart.stopped);
  });

  it('jumps to the Stopped Place when the two are close', async () => {
    const onJump = vi.fn();
    const close = { ...current, interaction: at(1, 10), stopped: at(1, 600) };
    renderWithProviders(<ConflictDialog manifest={far} current={close} onJump={onJump} onKeep={() => {}} />);
    await userEvent.click(screen.getByRole('button', { name: 'Jump there' }));
    expect(onJump).toHaveBeenCalledWith(close.stopped);
  });

  it('still jumps to a Chapter this device does not know', async () => {
    const onJump = vi.fn();
    const unknown = { ...current, interaction: undefined, stopped: { ...at(1, 5), chapterId: 'c9' } };
    renderWithProviders(<ConflictDialog manifest={manifest} current={unknown} onJump={onJump} onKeep={() => {}} />);
    await userEvent.click(screen.getByRole('button', { name: 'Jump there' }));
    expect(onJump).toHaveBeenCalledWith(unknown.stopped);
  });

  it('copes with a record without places', () => {
    renderWithProviders(<ConflictDialog manifest={manifest} current={{ ...current, interaction: undefined }} onJump={() => {}} onKeep={() => {}} />);
    expect(screen.getByRole('alertdialog')).toBeTruthy();
  });
});

describe('TimerControls', () => {
  const show = (props: Partial<React.ComponentProps<typeof TimerControls>>, onChange = vi.fn()) =>
    renderWithProviders(<TimerControls sleep={null} secondsLeft={0} stoppedBy={null} onChange={onChange} {...props} />);

  it('picks a timer', async () => {
    const onChange = vi.fn();
    show({}, onChange);
    const select = screen.getByRole('combobox', { name: 'Sleep timer' });
    await userEvent.selectOptions(select, '30');
    expect(onChange).toHaveBeenLastCalledWith(30);
    await userEvent.selectOptions(select, 'chapter');
    expect(onChange).toHaveBeenLastCalledWith('chapter');
  });

  it('shows the countdown and can switch the timer off', async () => {
    const onChange = vi.fn();
    show({ sleep: { kind: 'minutes', deadline: 1 }, secondsLeft: 125 }, onChange);
    expect(screen.getByText('Stops in 2:05')).toBeTruthy();
    const select = screen.getByRole('combobox', { name: 'Sleep timer' });
    await userEvent.selectOptions(select, 'running');
    expect(onChange).not.toHaveBeenCalled();
    await userEvent.selectOptions(select, 'off');
    expect(onChange).toHaveBeenLastCalledWith(null);
  });

  it('says why audio stopped', () => {
    show({ stoppedBy: 'cap' });
    expect(screen.getByRole('status').textContent).toContain('no activity');
  });

  it('says when the sleep timer stopped it', () => {
    show({ stoppedBy: 'sleep' });
    expect(screen.getByRole('status').textContent).toContain('sleep timer');
  });
});
