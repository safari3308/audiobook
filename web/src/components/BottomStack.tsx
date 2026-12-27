import { useCallback, useState, type ReactNode } from 'react';
import { useLocation } from 'react-router-dom';
import { useBottomSpace } from '../hooks/useBottomSpace';
import { useElementHeight } from '../hooks/useElementHeight';
import { useHideOnScroll } from '../hooks/useHideOnScroll';
import { useOnSessionPage } from '../hooks/useListeningSession';
import { useTouchClicks } from '../hooks/useTouchClicks';

interface Props {
  /** What stands above the navigation. */
  children: ReactNode;
  navigation: ReactNode;
}

/**
 * Everything docked at the bottom, one above the other, so nothing covers anything else. Scrolling down hides
 * the navigation: the whole stack slides down by its height, without the safe area, and the text never moves.
 */
export function BottomStack({ children, navigation }: Props) {
  const { pathname } = useLocation();
  const [focused, setFocused] = useState(false);
  const { hidden, show } = useHideOnScroll(pathname, useOnSessionPage(), focused);
  const [stack, height] = useElementHeight();
  const [nav, navHeight] = useElementHeight();
  const away = hidden && !focused;
  // All of it stands over the text, where selected lines may lie under it.
  const touchClicks = useTouchClicks();
  const root = useCallback(
    (element: HTMLDivElement | null) => {
      stack(element);
      const undo = touchClicks(element);
      // With a cleanup React does not call the ref with null.
      return () => {
        stack(null);
        undo?.();
      };
    },
    [stack, touchClicks]
  );
  // Away, the stack keeps the safe area below the bar, so the bar's top is that much higher.
  useBottomSpace(height, away ? `calc(${height - navHeight}px + env(safe-area-inset-bottom))` : `${height}px`);
  return (
    <div
      ref={root}
      data-over-text
      style={away ? { transform: `translateY(calc(${navHeight}px - env(safe-area-inset-bottom)))` } : undefined}
      className="pointer-events-none fixed inset-x-0 bottom-0 z-10 flex max-h-dvh flex-col wrap-anywhere motion-safe:transition-transform"
    >
      {children}
      <div
        ref={nav}
        onFocus={(e) => {
          // Focus from the keyboard only: a tapped tab must not pin the navigation.
          if (!e.target.matches(':focus-visible')) return;
          setFocused(true);
          show();
        }}
        onBlur={(e) => {
          if (!e.currentTarget.contains(e.relatedTarget)) setFocused(false);
        }}
        className="pointer-events-auto shrink-0 bg-surface-low"
      >
        {/* Away, what stays in the safe area is a plain filler. Not `visibility`: the links keep taking focus. */}
        <div className={`motion-safe:transition-opacity ${away ? 'pointer-events-none opacity-0' : ''}`}>{navigation}</div>
      </div>
    </div>
  );
}
