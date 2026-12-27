import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { useTouchClicks } from './useTouchClicks';

const clicks = vi.fn();
function Bar() {
  return (
    <div ref={useTouchClicks()}>
      <button type="button" onClick={() => clicks('stop')}>
        <span>Stop</span>
      </button>
      <a href="#there" onClick={() => clicks('link')}>Link</a>
      <input type="range" aria-label="Position" />
    </div>
  );
}

const at = (element: Element | null) => (document.elementFromPoint = () => element);
/** A whole touch; answers whether the browser was left to do its own handling. */
function tap(on: Element, lift: Element | null = on) {
  at(lift);
  const start = fireEvent.touchStart(on, { cancelable: true });
  const end = fireEvent.touchEnd(on, { cancelable: true, changedTouches: [{ clientX: 1, clientY: 1 }] });
  return { start, end };
}

afterEach(() => {
  delete document.documentElement.dataset.selecting;
  at(null);
  clicks.mockReset();
});

describe('useTouchClicks', () => {
  it('changes nothing without a selection', () => {
    render(<Bar />);
    expect(tap(screen.getByRole('button'))).toEqual({ start: true, end: true });
    expect(clicks).not.toHaveBeenCalled(); // the browser's own click does it
  });

  it('turns one touch into one click while text is selected', () => {
    document.documentElement.dataset.selecting = 'resting';
    render(<Bar />);
    expect(tap(screen.getByText('Stop'))).toEqual({ start: false, end: false });
    expect(clicks.mock.calls).toEqual([['stop']]);
    tap(screen.getByRole('link'));
    expect(clicks.mock.calls).toEqual([['stop'], ['link']]);
  });

  it('takes a touch on the text of a button', () => {
    document.documentElement.dataset.selecting = 'resting';
    render(<Bar />);
    const words = screen.getByText('Stop').firstChild as unknown as Element;
    at(screen.getByRole('button'));
    expect(fireEvent.touchStart(words, { cancelable: true })).toBe(false);
    fireEvent.touchEnd(words, { cancelable: true, changedTouches: [{ clientX: 1, clientY: 1 }] });
    expect(clicks.mock.calls).toEqual([['stop']]);
  });

  it('does nothing when the finger slides off, or the touch is cancelled', () => {
    document.documentElement.dataset.selecting = 'resting';
    render(<Bar />);
    tap(screen.getByRole('button'), screen.getByRole('link'));
    tap(screen.getByRole('button'), null);
    at(screen.getByRole('button'));
    fireEvent.touchStart(screen.getByRole('button'), { cancelable: true });
    fireEvent.touchCancel(screen.getByRole('button'));
    fireEvent.touchEnd(screen.getByRole('button'), { changedTouches: [{ clientX: 1, clientY: 1 }] });
    expect(clicks).not.toHaveBeenCalled();
  });

  it('leaves sliders alone', () => {
    document.documentElement.dataset.selecting = 'resting';
    render(<Bar />);
    expect(tap(screen.getByRole('slider'))).toEqual({ start: true, end: true });
    expect(clicks).not.toHaveBeenCalled();
  });

  describe('when the start of the touch cannot be cancelled', () => {
    const finger = { changedTouches: [{ clientX: 1, clientY: 1 }] };
    const begin = () => {
      document.documentElement.dataset.selecting = 'resting';
      render(<Bar />);
      fireEvent.touchStart(screen.getByRole('button'), { cancelable: false });
    };

    it('clicks once when its end can, and cancels that', () => {
      begin();
      at(screen.getByRole('button'));
      expect(fireEvent.touchEnd(screen.getByRole('button'), { cancelable: true, ...finger })).toBe(false);
      expect(clicks.mock.calls).toEqual([['stop']]);
    });

    it('does nothing when its end cannot either: the page is scrolling', () => {
      begin();
      at(screen.getByRole('button'));
      fireEvent.touchEnd(screen.getByRole('button'), { cancelable: false, ...finger });
      expect(clicks).not.toHaveBeenCalled();
    });

    it('does nothing when the finger has moved off', () => {
      begin();
      at(screen.getByRole('link'));
      fireEvent.touchEnd(screen.getByRole('button'), { cancelable: true, ...finger });
      expect(clicks).not.toHaveBeenCalled();
    });

    it('does nothing after the touch was cancelled', () => {
      begin();
      at(screen.getByRole('button'));
      fireEvent.touchCancel(screen.getByRole('button'));
      expect(fireEvent.touchEnd(screen.getByRole('button'), { cancelable: true, ...finger })).toBe(true);
      expect(clicks).not.toHaveBeenCalled();
    });

    it('changes nothing without a selection', () => {
      render(<Bar />);
      at(screen.getByRole('button'));
      fireEvent.touchStart(screen.getByRole('button'), { cancelable: false });
      expect(fireEvent.touchEnd(screen.getByRole('button'), { cancelable: true, ...finger })).toBe(true);
      expect(clicks).not.toHaveBeenCalled();
    });
  });
});
