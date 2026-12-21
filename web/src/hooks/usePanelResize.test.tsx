import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { usePanelResize } from './usePanelResize';

function Harness({ height = 300, maxHeight = 500, onCommit }: { height?: number; maxHeight?: number; onCommit: (h: number) => void }) {
  const r = usePanelResize({ height, maxHeight, onCommit });
  return (
    <div role="separator" tabIndex={0} aria-valuenow={r.height} data-dragging={r.dragging} {...r.handleProps}>
      handle
    </div>
  );
}
const sep = () => screen.getByRole('separator');
const frames: FrameRequestCallback[] = [];
const flush = () => {
  const run = frames.splice(0);
  act(() => run.forEach((f) => f(0)));
};

beforeEach(() => {
  vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => frames.push(cb));
  vi.stubGlobal('cancelAnimationFrame', () => frames.splice(0));
});
afterEach(() => {
  vi.unstubAllGlobals();
  frames.length = 0;
});

describe('usePanelResize', () => {
  it('drags up to grow, updates at most once per frame, and commits once on release', () => {
    const onCommit = vi.fn();
    render(<Harness onCommit={onCommit} />);
    fireEvent.pointerDown(sep(), { clientY: 500, button: 0, pointerId: 1 });
    expect(sep().getAttribute('data-dragging')).toBe('true');
    fireEvent.pointerMove(sep(), { clientY: 480 });
    fireEvent.pointerMove(sep(), { clientY: 450 });
    expect(frames).toHaveLength(1); // one scheduled update for two moves
    flush();
    expect(sep().getAttribute('aria-valuenow')).toBe('350');
    expect(onCommit).not.toHaveBeenCalled();
    fireEvent.pointerUp(sep());
    expect(onCommit).toHaveBeenCalledTimes(1);
    expect(onCommit).toHaveBeenCalledWith(350);
    expect(sep().getAttribute('data-dragging')).toBe('false');
  });

  it('keeps the height within the limits while dragging', () => {
    const onCommit = vi.fn();
    render(<Harness onCommit={onCommit} />);
    fireEvent.pointerDown(sep(), { clientY: 500, button: 0, pointerId: 1 });
    fireEvent.pointerMove(sep(), { clientY: -5000 });
    fireEvent.pointerUp(sep());
    expect(onCommit).toHaveBeenLastCalledWith(500);
    fireEvent.pointerDown(sep(), { clientY: 500, button: 0, pointerId: 1 });
    fireEvent.pointerMove(sep(), { clientY: 5000 });
    fireEvent.pointerUp(sep());
    expect(onCommit).toHaveBeenLastCalledWith(120);
  });

  it('ignores other buttons, moves without a press, and a release that changed nothing', () => {
    const onCommit = vi.fn();
    render(<Harness onCommit={onCommit} />);
    fireEvent.pointerMove(sep(), { clientY: 10 });
    fireEvent.pointerDown(sep(), { clientY: 500, button: 2, pointerId: 1 });
    expect(sep().getAttribute('data-dragging')).toBe('false');
    fireEvent.pointerDown(sep(), { clientY: 500, button: 0, pointerId: 1 });
    fireEvent.pointerUp(sep());
    expect(onCommit).not.toHaveBeenCalled();
  });

  it('a cancelled drag restores the height and commits nothing', () => {
    const onCommit = vi.fn();
    render(<Harness onCommit={onCommit} />);
    fireEvent.pointerDown(sep(), { clientY: 500, button: 0, pointerId: 1 });
    fireEvent.pointerMove(sep(), { clientY: 400 });
    flush();
    fireEvent.pointerCancel(sep());
    expect(onCommit).not.toHaveBeenCalled();
    expect(sep().getAttribute('aria-valuenow')).toBe('300');
  });

  it('resizes with the arrow keys, Shift and Page keys, and Home and End', async () => {
    const onCommit = vi.fn();
    render(<Harness onCommit={onCommit} />);
    sep().focus();
    await userEvent.keyboard('{ArrowUp}');
    expect(onCommit).toHaveBeenLastCalledWith(316);
    await userEvent.keyboard('{ArrowDown}');
    expect(onCommit).toHaveBeenLastCalledWith(284);
    await userEvent.keyboard('{Shift>}{ArrowUp}{/Shift}');
    expect(onCommit).toHaveBeenLastCalledWith(364);
    await userEvent.keyboard('{PageUp}');
    expect(onCommit).toHaveBeenLastCalledWith(364);
    await userEvent.keyboard('{PageDown}');
    expect(onCommit).toHaveBeenLastCalledWith(236);
    await userEvent.keyboard('{Home}');
    expect(onCommit).toHaveBeenLastCalledWith(120);
    await userEvent.keyboard('{End}');
    expect(onCommit).toHaveBeenLastCalledWith(500);
  });

  it('clamps key steps and leaves other keys and an unbounded End alone', async () => {
    const onCommit = vi.fn();
    const { rerender } = render(<Harness height={495} onCommit={onCommit} />);
    sep().focus();
    await userEvent.keyboard('{ArrowUp}');
    expect(onCommit).toHaveBeenLastCalledWith(500);
    await userEvent.keyboard('a{Tab}');
    expect(onCommit).toHaveBeenCalledTimes(1);
    rerender(<Harness height={300} maxHeight={Infinity} onCommit={onCommit} />);
    sep().focus();
    await userEvent.keyboard('{End}');
    expect(onCommit).toHaveBeenCalledTimes(1);
  });
});
