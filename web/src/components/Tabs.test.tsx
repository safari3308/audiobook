import { useState } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { activateLocale } from '../i18n';
import { renderWithProviders } from '../test/helpers';
import { Tabs, type TabItem } from './Tabs';

beforeEach(() => activateLocale('en'));

const items: TabItem[] = ['One', 'Two', 'Three'].map((n) => ({ key: n.toLowerCase(), label: n, title: n }));

function Harness({ activation, onClose, menu, overflowList }: { activation?: 'auto' | 'manual'; onClose?: (k: string) => void; menu?: (k: string) => { label: string; onSelect: () => void; disabled?: boolean }[]; overflowList?: boolean }) {
  const [active, setActive] = useState<string | null>('one');
  return <Tabs items={items} activeKey={active} onSelect={setActive} label="Demo" idPrefix="demo" activation={activation} onClose={onClose} menu={menu} overflowList={overflowList} />;
}
const tab = (n: string) => screen.getByRole('tab', { name: n });

describe('Tabs', () => {
  it('follows the ARIA tabs pattern: only the active tab is tabbable, arrows wrap, Home and End jump', async () => {
    renderWithProviders(<Harness />);
    expect(screen.getByRole('tablist', { name: 'Demo' })).toBeTruthy();
    expect(tab('One').getAttribute('tabindex')).toBe('0');
    expect(tab('Two').getAttribute('tabindex')).toBe('-1');
    tab('One').focus();
    await userEvent.keyboard('{ArrowLeft}');
    expect(tab('Three').getAttribute('aria-selected')).toBe('true');
    expect(document.activeElement).toBe(tab('Three'));
    await userEvent.keyboard('{ArrowRight}');
    expect(tab('One').getAttribute('aria-selected')).toBe('true');
    await userEvent.keyboard('{End}');
    expect(tab('Three').getAttribute('aria-selected')).toBe('true');
    await userEvent.keyboard('{Home}');
    expect(tab('One').getAttribute('aria-selected')).toBe('true');
  });

  it('manual activation only moves focus until Enter', async () => {
    renderWithProviders(<Harness activation="manual" />);
    tab('One').focus();
    await userEvent.keyboard('{ArrowRight}');
    expect(document.activeElement).toBe(tab('Two'));
    expect(tab('One').getAttribute('aria-selected')).toBe('true');
    await userEvent.keyboard('{Enter}');
    expect(tab('Two').getAttribute('aria-selected')).toBe('true');
  });

  it('falls back to the first tab being tabbable when nothing is active', () => {
    renderWithProviders(<Tabs items={items} activeKey={null} onSelect={() => {}} label="Demo" idPrefix="d" />);
    expect(tab('One').getAttribute('tabindex')).toBe('0');
  });

  it('closes with the close button, middle click and Delete', async () => {
    const onClose = vi.fn();
    renderWithProviders(<Harness onClose={onClose} />);
    await userEvent.click(screen.getByRole('button', { name: 'Close Two' }));
    expect(onClose).toHaveBeenLastCalledWith('two');
    fireEvent.mouseDown(tab('Three'), { button: 1 });
    fireEvent(tab('Three'), new MouseEvent('auxclick', { bubbles: true, cancelable: true, button: 1 }));
    expect(onClose).toHaveBeenLastCalledWith('three');
    tab('One').focus();
    await userEvent.keyboard('{Delete}');
    expect(onClose).toHaveBeenLastCalledWith('one');
  });

  it('has no close controls without onClose', () => {
    renderWithProviders(<Harness />);
    expect(screen.queryByRole('button', { name: /Close/ })).toBeNull();
  });

  it('opens a context menu, runs an action and dismisses with Escape', async () => {
    const run = vi.fn();
    renderWithProviders(<Harness menu={(k) => [{ label: `Act ${k}`, onSelect: run }, { label: 'Off', onSelect: () => {}, disabled: true }]} />);
    await userEvent.pointer({ keys: '[MouseRight]', target: tab('Two') });
    const menu = screen.getByRole('menu', { name: 'Tab actions' });
    expect(menu).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByRole('menuitem', { name: 'Act two' }));
    await userEvent.keyboard('{ArrowDown}'); // the disabled entry is skipped, so it wraps to the first
    expect(document.activeElement).toBe(screen.getByRole('menuitem', { name: 'Act two' }));
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('menu')).toBeNull();
    expect(document.activeElement).toBe(tab('Two'));
    await userEvent.pointer({ keys: '[MouseRight]', target: tab('Three') });
    await userEvent.click(screen.getByRole('menuitem', { name: 'Act three' }));
    expect(run).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('dismisses the menu on an outside click and moves with Home, End and ArrowUp', async () => {
    renderWithProviders(<Harness menu={() => [{ label: 'A', onSelect: () => {} }, { label: 'B', onSelect: () => {} }, { label: 'C', onSelect: () => {} }]} />);
    await userEvent.pointer({ keys: '[MouseRight]', target: tab('One') });
    await userEvent.keyboard('{End}');
    expect(document.activeElement).toBe(screen.getByRole('menuitem', { name: 'C' }));
    await userEvent.keyboard('{ArrowUp}');
    expect(document.activeElement).toBe(screen.getByRole('menuitem', { name: 'B' }));
    await userEvent.keyboard('{Home}');
    expect(document.activeElement).toBe(screen.getByRole('menuitem', { name: 'A' }));
    await userEvent.click(document.body);
    expect(screen.queryByRole('menu')).toBeNull();
    await userEvent.pointer({ keys: '[MouseRight]', target: tab('One') });
    await userEvent.keyboard('{Tab}');
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('lists every tab behind the chevron and opens the chosen one', async () => {
    renderWithProviders(<Harness overflowList />);
    const chevron = screen.getByRole('button', { name: 'Open tabs' });
    await userEvent.click(chevron);
    expect(screen.getAllByRole('menuitem').map((x) => x.textContent)).toEqual(['One', 'Two', 'Three']);
    expect(screen.getByRole('menuitem', { name: 'One' }).getAttribute('aria-current')).toBe('true');
    await userEvent.click(screen.getByRole('menuitem', { name: 'Three' }));
    expect(tab('Three').getAttribute('aria-selected')).toBe('true');
    await userEvent.click(chevron);
    await userEvent.click(chevron); // toggles closed
    expect(screen.queryByRole('menu')).toBeNull();
  });
});
