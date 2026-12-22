import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, renderHook } from '@testing-library/react';
import { loadLayout, saveLayout } from '../lib/layoutStorage';
import { usePanelLayout, usePanelShortcut } from './usePanelLayout';

const stored = () => loadLayout(window.localStorage, 'b1').panel;

describe('usePanelLayout', () => {
  it('keeps the height unset until the author resizes, and reads the old default 260 as unset', () => {
    window.localStorage.clear();
    const first = renderHook(() => usePanelLayout('b1', 1000));
    expect(stored().height).toBeNull();
    first.unmount();
    window.localStorage.setItem('audiobook.studio.layout.b1', JSON.stringify({ panel: { height: 260, open: true, tab: 'narration' } }));
    const { result } = renderHook(() => usePanelLayout('b1', 1000));
    expect(result.current.height).toBe(320);
    expect(JSON.parse(window.localStorage.getItem('audiobook.studio.layout.b1') ?? '{}').panel.height).toBeNull();
    act(() => result.current.setHeight(300));
    expect(stored().height).toBe(300);
  });

  it('starts closed on Narration at the default height', () => {
    const { result } = renderHook(() => usePanelLayout('b1', 1000));
    expect(result.current).toMatchObject({ open: false, tab: 'narration', height: 320, maximized: false });
  });

  it('clamps the height to 120 px and 60 % of the column, and remembers the choice', () => {
    const { result } = renderHook(() => usePanelLayout('b1', 1000));
    act(() => result.current.setHeight(40));
    expect(result.current.height).toBe(120);
    act(() => result.current.setHeight(5000));
    expect(result.current.height).toBe(600);
    act(() => result.current.setHeight(333));
    expect(stored().height).toBe(333);
  });

  it('shrinks the shown height with the window without rewriting the stored one', () => {
    saveLayout(window.localStorage, 'b1', { panel: { height: 500, open: true, tab: 'narration' } });
    const { result, rerender } = renderHook(({ h }) => usePanelLayout('b1', h), { initialProps: { h: 1000 } });
    expect(result.current.height).toBe(500);
    rerender({ h: 400 });
    expect(result.current.height).toBe(240);
    expect(stored().height).toBe(500);
    rerender({ h: 1000 });
    expect(result.current.height).toBe(500);
  });

  it('opens, closes, toggles and switches tabs, and restores them for the same Book only', () => {
    const first = renderHook(() => usePanelLayout('b1', 1000));
    act(() => first.result.current.setTab('problems'));
    act(() => first.result.current.toggle());
    expect(first.result.current).toMatchObject({ open: true, tab: 'problems' });
    first.unmount();
    expect(renderHook(() => usePanelLayout('b1', 1000)).result.current).toMatchObject({ open: true, tab: 'problems' });
    expect(renderHook(() => usePanelLayout('b2', 1000)).result.current).toMatchObject({ open: false, tab: 'narration' });
  });

  it('show opens the panel on a tab', () => {
    const { result } = renderHook(() => usePanelLayout('b1', 1000));
    act(() => result.current.setOpen(false));
    act(() => result.current.show('problems'));
    expect(result.current).toMatchObject({ open: true, tab: 'problems' });
  });

  it('maximize is transient and ends when the panel closes', () => {
    const { result } = renderHook(() => usePanelLayout('b1', 1000));
    act(() => result.current.setOpen(true));
    act(() => result.current.toggleMaximized());
    expect(result.current.maximized).toBe(true);
    act(() => result.current.restore());
    expect(result.current).toMatchObject({ open: true, maximized: false });
    act(() => result.current.toggleMaximized());
    act(() => result.current.setOpen(false));
    expect(result.current.maximized).toBe(false);
    act(() => result.current.setOpen(true));
    expect(result.current.maximized).toBe(false);
    expect(renderHook(() => usePanelLayout('b1', 1000)).result.current.maximized).toBe(false);
  });

  it('does not clobber the tab layout of the Book', () => {
    saveLayout(window.localStorage, 'b1', { tabs: { tabs: [{ key: 'chapter:a', kind: 'chapter', chapterId: 'a', pinned: true }], activeKey: 'chapter:a' } });
    const { result } = renderHook(() => usePanelLayout('b1', 1000));
    act(() => result.current.setTab('problems'));
    const l = loadLayout(window.localStorage, 'b1');
    expect(l.tabs.tabs).toHaveLength(1);
  });

  it('works when storage throws', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('denied');
    });
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('denied');
    });
    const { result } = renderHook(() => usePanelLayout('b1', 1000));
    act(() => result.current.setTab('problems'));
    expect(result.current.tab).toBe('problems');
    vi.restoreAllMocks();
  });
});

describe('usePanelShortcut', () => {
  afterEach(() => document.body.replaceChildren());
  const press = (init: KeyboardEventInit, target: Window | Node = window) => fireEvent.keyDown(target, { code: 'KeyJ', key: 'j', ...init });

  it('runs on the platform key and calls preventDefault', () => {
    const fn = vi.fn();
    renderHook(() => usePanelShortcut(fn, false));
    const notCancelled = press({ ctrlKey: true });
    expect(fn).toHaveBeenCalledTimes(1);
    expect(notCancelled).toBe(false);
    press({ metaKey: true });
    expect(fn).toHaveBeenCalledTimes(1);
  });

  it('uses Cmd on macOS', () => {
    const fn = vi.fn();
    renderHook(() => usePanelShortcut(fn, true));
    press({ ctrlKey: true });
    press({ metaKey: true });
    expect(fn).toHaveBeenCalledTimes(1);
  });

  it('ignores other keys, extra modifiers, repeats and composition', () => {
    const fn = vi.fn();
    renderHook(() => usePanelShortcut(fn, false));
    press({ ctrlKey: true, key: 'k', code: 'KeyK' });
    press({ ctrlKey: true, shiftKey: true });
    press({ ctrlKey: true, altKey: true });
    press({ ctrlKey: true, repeat: true });
    press({ ctrlKey: true, isComposing: true });
    press({});
    expect(fn).not.toHaveBeenCalled();
  });

  it('follows the typed letter, so Dvorak and AZERTY users get their own J', () => {
    const fn = vi.fn();
    renderHook(() => usePanelLayout('b1', 1000) && usePanelShortcut(fn, false));
    press({ ctrlKey: true, key: 'j', code: 'KeyH' }); // Dvorak: J is typed on another physical key
    expect(fn).toHaveBeenCalledTimes(1);
    press({ ctrlKey: true, key: 'J', code: 'KeyH' });
    expect(fn).toHaveBeenCalledTimes(2);
    press({ ctrlKey: true, key: 'h', code: 'KeyJ' }); // the physical J position types H
    expect(fn).toHaveBeenCalledTimes(2);
  });

  it('falls back to the physical key when the layout has no Latin letter', () => {
    const fn = vi.fn();
    renderHook(() => usePanelShortcut(fn, false));
    press({ ctrlKey: true, key: 'о', code: 'KeyJ' });
    expect(fn).toHaveBeenCalledTimes(1);
  });

  it('stays quiet while a menu is open and for an event another handler already took', () => {
    const fn = vi.fn();
    renderHook(() => usePanelShortcut(fn, false));
    const menu = document.createElement('div');
    menu.setAttribute('role', 'menu');
    document.body.append(menu);
    press({ ctrlKey: true });
    expect(fn).not.toHaveBeenCalled();
    menu.remove();
    const taken = (e: Event) => e.preventDefault();
    document.body.addEventListener('keydown', taken);
    press({ ctrlKey: true, cancelable: true }, document.body);
    document.body.removeEventListener('keydown', taken);
    expect(fn).not.toHaveBeenCalled();
  });

  it('works from a text field: it is not a text-editing key', () => {
    const fn = vi.fn();
    renderHook(() => usePanelShortcut(fn, false));
    const input = document.createElement('input');
    document.body.append(input);
    press({ ctrlKey: true }, input);
    expect(fn).toHaveBeenCalledTimes(1);
  });

  it('stays quiet while a modal dialog is open', () => {
    const fn = vi.fn();
    renderHook(() => usePanelShortcut(fn, false));
    const dialog = document.createElement('div');
    dialog.setAttribute('aria-modal', 'true');
    document.body.append(dialog);
    press({ ctrlKey: true });
    expect(fn).not.toHaveBeenCalled();
    dialog.remove();
    press({ ctrlKey: true });
    expect(fn).toHaveBeenCalledTimes(1);
  });

  it('always calls the newest callback and removes its listener on unmount', () => {
    const a = vi.fn();
    const b = vi.fn();
    const { rerender, unmount } = renderHook(({ fn }) => usePanelShortcut(fn, false), { initialProps: { fn: a } });
    rerender({ fn: b });
    press({ ctrlKey: true });
    expect(a).not.toHaveBeenCalled();
    expect(b).toHaveBeenCalledTimes(1);
    unmount();
    press({ ctrlKey: true });
    expect(b).toHaveBeenCalledTimes(1);
  });
});
