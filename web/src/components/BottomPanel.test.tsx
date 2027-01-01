import { useRef } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders } from '../test/helpers';
import { usePanelLayout, usePanelShortcut } from '../hooks/usePanelLayout';
import { BottomPanel } from './BottomPanel';
import { PanelLine } from './PanelLine';

beforeEach(() => {
  activateLocale('en');
  localStorage.setItem('audiobook.studio.layout.b1', JSON.stringify({ panel: { open: true } })); // a new Book starts with it closed
});

function Harness({ running = false, problemCount = 0, spellCount = 0, column = 1000 }: { running?: boolean; problemCount?: number; spellCount?: number; column?: number }) {
  const panel = usePanelLayout('b1', column);
  usePanelShortcut(panel.toggle, false);
  const toggle = useRef<HTMLButtonElement>(null);
  return (
    <>
      <input aria-label="outside" />
      <BottomPanel panel={panel} running={running} problemCount={problemCount} spellCount={spellCount} returnFocusTo={toggle} narration={<button type="button">narration body</button>} problems={<p>problems body</p>} spellcheck={<p>spellcheck body</p>} />
      {panel.open ? null : <PanelLine latest={null} problems={problemCount} tts="reachable" shortcut="Ctrl+J" onOpen={() => panel.setOpen(true)} onShowNarration={() => panel.show('narration')} onShowProblems={() => panel.show('problems')} toggleRef={toggle} />}
    </>
  );
}
const panel = () => screen.getByLabelText('Panel');
const handle = () => screen.getByRole('separator', { name: 'Resize panel' });

describe('BottomPanel', () => {
  it('shows the Narration tab by default with ARIA tabs', async () => {
    renderWithProviders(<Harness />);
    const narration = screen.getByRole('tab', { name: 'Console' });
    expect(narration.getAttribute('aria-selected')).toBe('true');
    expect(screen.getByRole('tab', { name: 'Problems' }).getAttribute('tabindex')).toBe('-1');
    expect(screen.getByText('narration body')).toBeTruthy();
    narration.focus();
    await userEvent.keyboard('{ArrowRight}');
    expect(screen.getByText('problems body')).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByRole('tab', { name: 'Problems' }));
    expect(screen.queryByRole('button', { name: 'narration body' })).toBeNull(); // hidden, but still mounted
    expect(document.body.textContent).toContain('narration body');
  });

  it('shows the running dot and the Problems count in the tabs', () => {
    renderWithProviders(<Harness running problemCount={3} />);
    expect(screen.getByRole('tab', { name: 'Problems 3' })).toBeTruthy();
    // Screen readers get the state from the name, not only from the dot
    expect(screen.getByRole('tab', { name: 'Console, running' }).title).toBe('Console (narration running)');
    expect(screen.getByRole('tab', { name: 'Console, running' }).querySelector('[aria-hidden="true"]')).toBeTruthy();
  });

  it('has no dot and no badge when idle and clean', () => {
    renderWithProviders(<Harness />);
    expect(screen.getByRole('tab', { name: 'Console' }).title).toBe('Console');
    expect(screen.getByRole('tab', { name: 'Problems' }).textContent).toBe('Problems');
  });

  it('resizes with the keyboard and exposes the value to assistive technology', async () => {
    renderWithProviders(<Harness />);
    expect(handle().getAttribute('aria-valuenow')).toBe('320');
    expect(handle().getAttribute('aria-valuemin')).toBe('120');
    expect(handle().getAttribute('aria-valuemax')).toBe('600');
    handle().focus();
    await userEvent.keyboard('{ArrowUp}');
    expect(handle().getAttribute('aria-valuenow')).toBe('336');
    expect(panel().style.height).toBe('336px');
    await userEvent.keyboard('{Home}');
    expect(panel().style.height).toBe('120px');
    await userEvent.keyboard('{End}');
    expect(panel().style.height).toBe('600px');
  });

  it('resizes by dragging the top edge', () => {
    renderWithProviders(<Harness />);
    fireEvent.pointerDown(handle(), { clientY: 600, button: 0, pointerId: 1 });
    fireEvent.pointerMove(handle(), { clientY: 500 });
    fireEvent.pointerUp(handle());
    expect(panel().style.height).toBe('420px');
  });

  it('closes, hides the content but keeps it mounted, and returns focus to the toggle in the line that replaces it', async () => {
    renderWithProviders(<Harness />);
    const body = screen.getByRole('button', { name: 'narration body' });
    body.focus();
    await userEvent.click(screen.getByRole('button', { name: 'Close panel' }));
    expect(panel().hidden).toBe(true);
    expect(document.body.contains(body)).toBe(true);
    const toggle = screen.getByRole('button', { name: 'Open panel' });
    expect(document.activeElement).toBe(toggle);
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    expect(toggle.title).toBe('Open panel (Ctrl+J)');
  });

  it('does not pull focus to the toggle when focus had already dropped to the page before the panel closed', async () => {
    renderWithProviders(<Harness />);
    screen.getByRole('button', { name: 'narration body' }).focus();
    await userEvent.click(document.body); // a click on blank space: focus drops, nothing else takes it
    expect(document.activeElement).toBe(document.body);
    await userEvent.keyboard('{Control>}j{/Control}');
    expect(panel().hidden).toBe(true);
    expect(document.activeElement).toBe(document.body);
  });

  it('wires each tab to a focusable tabpanel with its own id', async () => {
    renderWithProviders(<Harness />);
    const narration = screen.getByRole('tab', { name: 'Console' });
    const body = screen.getByRole('tabpanel', { name: 'Console' });
    expect(narration.getAttribute('aria-controls')).toBe(body.id);
    expect(body.getAttribute('tabindex')).toBe('0');
    await userEvent.click(screen.getByRole('tab', { name: 'Problems' }));
    const problems = screen.getByRole('tabpanel', { name: 'Problems' });
    expect(screen.getByRole('tab', { name: 'Problems' }).getAttribute('aria-controls')).toBe(problems.id);
    expect(problems.id).not.toBe(body.id);
    expect(problems.getAttribute('tabindex')).toBe('0');
  });

  it('does not steal focus on close when focus was elsewhere', async () => {
    renderWithProviders(<Harness />);
    screen.getByRole('button', { name: 'narration body' }).focus();
    const outside = screen.getByRole('textbox', { name: 'outside' });
    outside.focus();
    await userEvent.keyboard('{Control>}j{/Control}');
    expect(panel().hidden).toBe(true);
    expect(document.activeElement).toBe(outside);
  });

  it('Cmd/Ctrl+J toggles from a text field, hands focus back when the panel closes and focuses its tab when it opens', async () => {
    renderWithProviders(<Harness />);
    const outside = screen.getByRole('textbox', { name: 'outside' });
    outside.focus();
    await userEvent.keyboard('{Control>}j{/Control}');
    expect(panel().hidden).toBe(true);
    await userEvent.keyboard('{Control>}j{/Control}');
    expect(panel().hidden).toBe(false);
    expect(document.activeElement).toBe(screen.getByRole('tab', { name: 'Console' }));
    await userEvent.keyboard('{Control>}j{/Control}');
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Open panel' })); // focus was inside the panel
  });

  it('maximizes and restores, and hides the resize handle while maximized', async () => {
    renderWithProviders(<Harness />);
    await userEvent.click(screen.getByRole('button', { name: 'Maximize panel' }));
    expect(screen.queryByRole('separator')).toBeNull();
    expect(panel().className).toContain('flex-1');
    expect(screen.getByRole('button', { name: 'Restore panel size' }).getAttribute('aria-pressed')).toBe('true');
    await userEvent.click(screen.getByRole('button', { name: 'Restore panel size' }));
    expect(handle()).toBeTruthy();
  });

  it('remembers height, open state and tab across a remount', async () => {
    const first = renderWithProviders(<Harness />);
    handle().focus();
    await userEvent.keyboard('{ArrowUp}{ArrowUp}');
    await userEvent.click(screen.getByRole('tab', { name: 'Problems' }));
    await userEvent.click(screen.getByRole('button', { name: 'Close panel' }));
    first.unmount();
    renderWithProviders(<Harness />);
    expect(panel().hidden).toBe(true);
    expect(panel().style.height).toBe('352px');
    expect(screen.getByRole('tab', { name: 'Problems', hidden: true }).getAttribute('aria-selected')).toBe('true');
  });

  it('keeps the panel within 60 % of a short column', () => {
    renderWithProviders(<Harness column={300} />);
    expect(panel().style.height).toBe('180px');
    expect(vi.isMockFunction(console.error)).toBe(false);
  });

  it('shows the Spell Check tab with its badge count', async () => {
    renderWithProviders(<Harness spellCount={5} />);
    const tab = screen.getByRole('tab', { name: 'Spell Check 5' });
    expect(tab.title).toBe('Spell Check (5)');
    await userEvent.click(tab);
    expect(screen.getByText('spellcheck body')).toBeTruthy();
    expect(tab.getAttribute('aria-selected')).toBe('true');
  });
});
