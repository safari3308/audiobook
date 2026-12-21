import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import { useElementHeight } from './useElementHeight';

function Probe() {
  const [ref, height] = useElementHeight();
  return (
    <div ref={ref} data-testid="box">
      {height}
    </div>
  );
}

afterEach(() => vi.unstubAllGlobals());

describe('useElementHeight', () => {
  it('measures the element when it is attached', () => {
    render(<Probe />);
    expect(screen.getByTestId('box').textContent).toBe('800'); // the test setup gives every element 800 px
  });

  it('follows the window when ResizeObserver is missing, and stops after unmount', () => {
    vi.stubGlobal('ResizeObserver', undefined);
    const spy = vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(500);
    const view = render(<Probe />);
    expect(screen.getByTestId('box').textContent).toBe('500');
    spy.mockReturnValue(420);
    act(() => void window.dispatchEvent(new Event('resize')));
    expect(screen.getByTestId('box').textContent).toBe('420');
    const remove = vi.spyOn(window, 'removeEventListener');
    view.unmount();
    expect(remove).toHaveBeenCalledWith('resize', expect.any(Function));
    spy.mockRestore();
  });
});
