import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useRef } from 'react';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { SelectionMenu } from '../components/SelectionMenu';
import { activateLocale } from '../i18n';
import { clearSelection, selectText } from '../test/selectText';
import { dropSelection, GONE_MS, SCROLL_REST_MS, SETTLE_MS, useTextSelection } from './useTextSelection';
import { I18nProvider } from '@lingui/react';
import { i18n } from '@lingui/core';

const chosen = vi.fn();
let renders = 0;

function Harness({ confine = false, own = false, bare = false }: { confine?: boolean; own?: boolean; bare?: boolean }) {
  const text = useRef<HTMLDivElement>(null);
  const menu = useRef<HTMLDivElement>(null);
  const scroller = useRef<HTMLDivElement>(null);
  const s = useTextSelection({ text, menu, confine, scroller: own ? scroller : undefined });
  renders++;
  return (
    <div ref={scroller} data-testid="scroller">
      <div ref={text}>
        <span data-sentence="a" data-testid="a" tabIndex={0}>Một hai ba. </span>
        <span data-sentence="b" data-testid="b" tabIndex={-1}>Bốn năm. </span>
      </div>
      <p data-testid="out">Ngoài.</p>
      <button type="button" onClick={() => s.choose('a')}>choose</button>
      <button type="button" onClick={() => s.choose('nothing')}>choose nothing</button>
      {s.selected && !bare ? (
        <SelectionMenu
          menu={menu}
          hidden={s.changing}
          focus={s.keyboardChoice}
          className=""
          entries={[{ id: 'go', label: 'Go', onChoose: () => chosen(s.selected) }]}
        />
      ) : null}
    </div>
  );
}

const show = (props?: Parameters<typeof Harness>[0]) =>
  render(
    <I18nProvider i18n={i18n}>
      <Harness {...props} />
    </I18nProvider>
  );
const menu = () => screen.queryByRole('toolbar', { name: 'Selected text' });
const wait = (ms: number) => act(() => vi.advanceTimersByTime(ms));
const selecting = () => document.documentElement.dataset.selecting;
const a = () => screen.getByTestId('a');
const b = () => screen.getByTestId('b');
const setRects = (value: () => DOMRectList) => Object.defineProperty(Range.prototype, 'getClientRects', { configurable: true, value });
/** jsdom lays nothing out: where the selected lines and the menu are. */
function layout(lines: number[], menuTop = 600) {
  setRects(() => lines.map((bottom) => ({ top: bottom - 20, bottom })) as unknown as DOMRectList);
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ top: menuTop, bottom: menuTop + 60 } as DOMRect);
}
const noRects = Range.prototype.getClientRects;

beforeEach(() => {
  activateLocale('en');
  vi.useFakeTimers();
  chosen.mockReset();
  renders = 0;
  window.scrollBy = vi.fn();
  window.innerHeight = 800;
});
afterEach(() => {
  clearSelection();
  setRects(noRects);
  vi.restoreAllMocks();
  vi.useRealTimers();
});

describe('useTextSelection', () => {
  it('hides the menu while the selection changes, and redraws only when it differs', () => {
    show();
    selectText(a(), 0, a(), 3);
    expect(menu()!.classList).toContain('invisible');
    expect(selecting()).toBe('changing');
    wait(SETTLE_MS);
    expect(menu()!.classList).not.toContain('invisible');
    expect(selecting()).toBe('resting');

    const before = renders;
    selectText(a(), 0, a(), 3);
    act(() => void document.dispatchEvent(new Event('selectionchange')));
    wait(SETTLE_MS);
    expect(renders).toBe(before);
    expect(menu()!.classList).not.toContain('invisible');

    selectText(a(), 0, b(), 3);
    expect(selecting()).toBe('changing');
  });

  it('keeps the selection for the click when the browser drops it under the finger', () => {
    show();
    selectText(a(), 4, a(), 7);
    wait(SETTLE_MS);
    const button = screen.getByRole('button', { name: 'Go' });
    fireEvent.pointerDown(button, { pointerType: 'touch' });
    clearSelection();
    wait(GONE_MS * 3); // a finger that stays down keeps the menu
    fireEvent.pointerUp(button, { pointerType: 'touch' });
    fireEvent.click(button);
    expect(chosen).toHaveBeenCalledWith({ sentenceId: 'a', sentenceIndex: 0, start: 4, text: 'hai' });
    wait(GONE_MS);
    expect(menu()).toBeNull();
    expect(selecting()).toBeUndefined();
  });

  it('goes away with the selection, after a moment', () => {
    show();
    selectText(a());
    clearSelection();
    wait(GONE_MS - 1);
    expect(menu()).not.toBeNull();
    wait(1);
    expect(menu()).toBeNull();
  });

  it('never shows the menu of a selection that went away before it rested', () => {
    show();
    selectText(a(), 0, a(), 3);
    wait(100);
    clearSelection();
    wait(SETTLE_MS);
    expect(menu()!.classList).toContain('invisible');
    wait(GONE_MS);
    expect(menu()).toBeNull();
    // Dropped and back again before it rested: it still comes to rest.
    selectText(a(), 0, a(), 3);
    clearSelection();
    selectText(a(), 0, a(), 3);
    wait(SETTLE_MS);
    expect(menu()!.classList).not.toContain('invisible');
  });

  it('takes no notice of a selection outside the text', () => {
    show();
    selectText(screen.getByTestId('out'));
    expect(menu()).toBeNull();
    selectText(a());
    selectText(screen.getByTestId('out'));
    wait(GONE_MS);
    expect(menu()).toBeNull();
  });

  it('selects a whole Sentence for the keyboard and gives the focus back on Escape', () => {
    show();
    a().focus();
    const add = vi.spyOn(window.getSelection()!, 'addRange');
    fireEvent.click(screen.getByRole('button', { name: 'choose' }));
    expect(menu()!.classList).not.toContain('invisible');
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Go' }));
    expect(String(add.mock.calls[0][0])).toBe('Một hai ba. ');
    // What the browser says about that selection changes nothing, also when it has dropped it.
    act(() => void document.dispatchEvent(new Event('selectionchange')));
    expect(menu()!.classList).not.toContain('invisible');
    clearSelection();
    wait(GONE_MS * 2);
    expect(menu()).not.toBeNull();
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(menu()).toBeNull();
    expect(document.activeElement).toBe(a());
  });

  it('drops a keyboard choice when something else is pressed, and ignores an unknown Sentence', () => {
    show();
    fireEvent.click(screen.getByRole('button', { name: 'choose nothing' }));
    expect(menu()).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'choose' }));
    fireEvent.pointerDown(screen.getByRole('button', { name: 'Go' }));
    expect(menu()).not.toBeNull();
    fireEvent.pointerDown(screen.getByTestId('out'));
    expect(menu()).toBeNull();
    expect(window.getSelection()!.rangeCount).toBe(0);
    // A new selection by hand replaces a keyboard choice.
    fireEvent.click(screen.getByRole('button', { name: 'choose' }));
    selectText(b(), 0, b(), 3);
    wait(SETTLE_MS);
    fireEvent.click(screen.getByRole('button', { name: 'Go' }));
    expect(chosen).toHaveBeenLastCalledWith(expect.objectContaining({ sentenceId: 'b', text: 'Bốn' }));
  });

  it('is dropped by what opens over the text', () => {
    show();
    selectText(a());
    act(() => dropSelection());
    expect(menu()).toBeNull();
    expect(window.getSelection()!.rangeCount).toBe(0);
  });

  it('confines selecting to the text only while asked to', () => {
    const view = show({ confine: true });
    expect(document.documentElement.dataset.confineSelection).toBe('');
    view.unmount();
    expect(document.documentElement.dataset.confineSelection).toBeUndefined();
  });

  it('scrolls a handle out from under the menu, also after scrolling rests', () => {
    show();
    layout([300, 650]);
    selectText(a(), 0, b(), 3);
    wait(SETTLE_MS);
    expect(window.scrollBy).toHaveBeenCalledWith({ top: 650 - 600 + 84 });

    vi.mocked(window.scrollBy).mockClear();
    layout([560, 2000]); // the end is far below the screen, the start just above the menu
    fireEvent.scroll(document);
    fireEvent.scroll(document);
    wait(SCROLL_REST_MS);
    expect(window.scrollBy).toHaveBeenCalledExactlyOnceWith({ top: 560 - 600 + 84 });

    vi.mocked(window.scrollBy).mockClear();
    layout([200, 500]); // clear of it
    fireEvent.scroll(document);
    wait(SCROLL_REST_MS);
    expect(window.scrollBy).not.toHaveBeenCalled();
  });

  it('does not scroll for a choice made with the keyboard', () => {
    show();
    layout([590]);
    fireEvent.click(screen.getByRole('button', { name: 'choose' }));
    fireEvent.scroll(document);
    wait(SCROLL_REST_MS);
    expect(window.scrollBy).not.toHaveBeenCalled();
  });

  it('scrolls nothing for a menu that is gone', () => {
    const view = show();
    selectText(a());
    wait(SETTLE_MS);
    view.rerender(
      <I18nProvider i18n={i18n}>
        <Harness bare />
      </I18nProvider>
    );
    layout([300], 0); // as a removed element measures
    vi.mocked(window.scrollBy).mockClear();
    fireEvent.scroll(document);
    wait(SCROLL_REST_MS);
    expect(window.scrollBy).not.toHaveBeenCalled();
  });

  it('scrolls what holds the text, and never for the mouse', () => {
    show({ own: true });
    const scroller = screen.getByTestId('scroller');
    scroller.scrollBy = vi.fn();
    layout([590]);
    fireEvent.scroll(document); // nothing selected
    fireEvent.pointerDown(a(), { pointerType: 'mouse' });
    selectText(a());
    wait(SETTLE_MS);
    expect(scroller.scrollBy).not.toHaveBeenCalled();
    fireEvent.pointerDown(a(), { pointerType: 'touch' });
    selectText(a(), 0, a(), 3);
    wait(SETTLE_MS);
    expect(scroller.scrollBy).toHaveBeenCalledWith({ top: 590 - 600 + 84 });
    expect(window.scrollBy).not.toHaveBeenCalled();
  });
});
