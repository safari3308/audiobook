import { describe, expect, it, vi } from 'vitest';
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { renderWithProviders } from '../test/helpers';
import { Menu } from './Menu';

const run = vi.fn();
function show() {
  run.mockClear();
  renderWithProviders(
    <>
      <Menu
        label="Things"
        actions={() => [
          { id: 'a', label: 'First', onSelect: () => run('a') },
          { id: 'b', label: 'Second', onSelect: () => run('b'), reason: 'Not now' },
          { id: 'c', label: 'Third', onSelect: () => run('c'), separated: true, danger: true },
        ]}
      />
      <p>elsewhere</p>
    </>
  );
  return screen.getByRole('button', { name: 'Things' });
}
const focused = () => document.activeElement?.textContent;

describe('Menu', () => {
  it('opens and moves with the keyboard, and closing gives focus back', async () => {
    const button = show();
    button.focus();
    await userEvent.keyboard('{ArrowDown}');
    expect(button.getAttribute('aria-expanded')).toBe('true');
    expect(focused()).toBe('First');
    await userEvent.keyboard('{ArrowUp}');
    expect(focused()).toBe('Third');
    await userEvent.keyboard('{Home}{ArrowDown}');
    expect(focused()).toBe('SecondNot now');
    await userEvent.keyboard('{End}');
    expect(focused()).toBe('Third');
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('menu')).toBeNull();
    expect(document.activeElement).toBe(button);
    await userEvent.keyboard('{ArrowUp}');
    expect(focused()).toBe('Third'); // from below
    await userEvent.keyboard('{Enter}');
    expect(run.mock.calls).toEqual([['c']]);
    expect(document.activeElement).toBe(button);
  });

  it('does nothing for an item with a reason and stays open', async () => {
    await userEvent.click(show());
    await userEvent.click(screen.getByRole('menuitem', { name: /Second/ }));
    expect(run).not.toHaveBeenCalled();
    expect(screen.getByRole('menu')).toBeTruthy();
  });

  it('closes on a second click, a click elsewhere and Tab', async () => {
    const button = show();
    await userEvent.click(button);
    await userEvent.click(button);
    expect(screen.queryByRole('menu')).toBeNull();
    await userEvent.click(button);
    await userEvent.click(screen.getByText('elsewhere'));
    expect(screen.queryByRole('menu')).toBeNull();
    await userEvent.click(button);
    await userEvent.tab();
    expect(screen.queryByRole('menu')).toBeNull();
  });
});
